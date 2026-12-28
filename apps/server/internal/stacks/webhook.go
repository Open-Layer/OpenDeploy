package stacks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// Webhook is what a Git server needs to say to the panel that somebody pushed.
type Webhook struct {
	Enabled bool
	// Created says that the panel created it in the server of the repository.
	// Otherwise a person has to do it, with the address and the secret.
	Created bool
	URL     string
	Secret  string
	// Problem is why the panel could not create it, as one of the codes of the
	// API.
	Problem string
	// Panel is the address of the panel that an administrator chose for the
	// webhooks, or empty.
	Panel string
}

// WebhookChange turns the automatic deployment of a stack on or off.
type WebhookChange struct {
	On bool
	// Address is the one of the panel for the server of the repository, as
	// "https://panel.example.com". Without it, it is the one that an
	// administrator chose the last time.
	Address string
	// AnyCertificate asks that server to accept any certificate of the panel.
	AnyCertificate bool
	// Chooses says that whoever asks can choose the address. The server of the
	// repository sends the notices there, so another person could make it send
	// them to any place that it reaches.
	Chooses bool
}

// hookAddress is the setting with the address of the panel for the webhooks.
const hookAddress = "webhooks.address"

// panelAddress returns the address of the panel for a webhook.
func (s *Service) panelAddress(ctx context.Context, change WebhookChange) (string, error) {
	stored, _, err := s.Store.Setting(ctx, hookAddress)
	if err != nil {
		return "", err
	}
	if change.Address == "" {
		if stored == "" {
			return "", spec.Conflict("webhook.no_address", "an administrator has to say first which address the panel has for the server of the repository")
		}
		return stored, nil
	}
	address, valid := repositories.CleanAddress(change.Address)
	switch {
	case !valid:
		return "", invalidField("address", "invalid_format", "it is the address of the panel, as https://panel.example.com")
	case address == stored:
		return address, nil
	case !change.Chooses:
		return "", spec.Forbidden("webhook.other_address", "only an administrator can choose the address of the panel for the webhooks")
	}
	return address, s.Store.SetSetting(ctx, hookAddress, address)
}

func random() string {
	content := make([]byte, 32)
	_, _ = rand.Read(content)
	return hex.EncodeToString(content)
}

// HookPath is the operation of the API that receives the notices.
const HookPath = "/api/v1/hooks/git/"

func (s *Service) withRepository(ctx context.Context, name string) (int64, store.StackRepository, error) {
	id, repository, err := s.repositoryOf(ctx, name)
	switch {
	case err != nil:
		return 0, store.StackRepository{}, err
	case id == 0:
		return 0, store.StackRepository{}, s.unmanaged(ctx, name)
	case repository == nil || repository.Kind == store.KindUpload:
		return 0, store.StackRepository{}, spec.Conflict("stack.no_repository", "the stack does not have a repository")
	}
	return id, *repository, nil
}

// Webhook returns the webhook of a stack.
func (s *Service) Webhook(ctx context.Context, name string) (Webhook, error) {
	_, repository, err := s.withRepository(ctx, name)
	if err != nil {
		return Webhook{}, err
	}
	panel, _, err := s.Store.Setting(ctx, hookAddress)
	if err != nil || repository.Hook == "" {
		return Webhook{Panel: panel}, err
	}
	secret, err := s.Repositories.HookSecret(repository)
	if err != nil {
		return Webhook{}, err
	}
	return Webhook{Enabled: true, Created: repository.HookID != "", URL: repository.HookURL, Secret: secret, Panel: panel}, nil
}

// SetWebhook turns the automatic deployment of a stack on or off. It creates the
// webhook in the server of the repository, if the token of the account can do
// it.
func (s *Service) SetWebhook(ctx context.Context, name string, change WebhookChange) (Webhook, error) {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	id, repository, err := s.withRepository(ctx, name)
	if err != nil {
		return Webhook{}, err
	}
	if !change.On {
		s.deleteHook(ctx, name, repository)
		if err := s.Store.SetStackHook(ctx, id, store.StackRepository{}); err != nil {
			return Webhook{}, err
		}
		return s.Webhook(ctx, name)
	}
	address, err := s.panelAddress(ctx, change)
	if err != nil {
		return Webhook{}, err
	}
	s.deleteHook(ctx, name, repository)
	key, secret := random(), random()
	repository.Hook, repository.HookURL, repository.HookID, repository.HookAny = key, address+HookPath+key, "", change.AnyCertificate
	if repository.HookSecret, err = s.Repositories.SealHook(key, secret); err != nil {
		return Webhook{}, err
	}
	// The panel knows it before the server uses it.
	if err := s.Store.SetStackHook(ctx, id, repository); err != nil {
		return Webhook{}, err
	}
	out := Webhook{Enabled: true, URL: repository.HookURL, Secret: secret, Panel: address}
	out.Created, out.Problem, err = s.createHook(ctx, id, repository, secret)
	return out, err
}

// createHook creates a webhook in the server of the repository. A server that
// refuses it is not an error: a person can do it there.
func (s *Service) createHook(ctx context.Context, id int64, repository store.StackRepository, secret string) (created bool, problem string, err error) {
	from := repositories.SourceOf(repository)
	host, err := s.Repositories.Host(ctx, from)
	if err == nil && host.Token == "" {
		return false, "git.no_token", nil
	}
	if err == nil {
		repository.HookID, err = s.Repositories.Git.CreateHook(ctx, host, from.Path, git.Hook{URL: repository.HookURL, Secret: secret, Branch: repository.Branch, AnyCertificate: repository.HookAny})
		err = repositories.Explain(err)
	}
	if err != nil {
		var visible *spec.Error
		if !errors.As(err, &visible) {
			return false, "", err
		}
		return false, visible.Code, nil
	}
	return true, "", s.Store.SetStackHook(context.WithoutCancel(ctx), id, repository)
}

// deleteHook deletes a webhook from the server of its repository, if the panel
// created it. Its address stops working in any case.
func (s *Service) deleteHook(ctx context.Context, name string, repository store.StackRepository) {
	if repository.HookID == "" {
		return
	}
	from := repositories.SourceOf(repository)
	host, err := s.Repositories.Host(ctx, from)
	if err == nil {
		err = s.Repositories.Git.DeleteHook(ctx, host, from.Path, repository.HookID)
	}
	if err != nil && !errors.Is(err, git.ErrNotFound) {
		s.Log.Warn("could not delete a webhook from the server of its repository", "stack", name, "repository", repository.Repository, "error", err)
	}
}

// moveHook puts the webhook of a stack in its new repository, with the same
// address and secret.
func (s *Service) moveHook(ctx context.Context, name string, before store.StackRepository) {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	id, now, err := s.repositoryOf(ctx, name)
	if err == nil && now != nil && now.Kind == store.KindUpload {
		// Nobody pushes to code that somebody uploads.
		s.deleteHook(ctx, name, before)
		return
	}
	if err != nil || now == nil || before.Hook == "" || before.Hook != now.Hook ||
		before.Account == now.Account && before.Address == now.Address && before.Repository == now.Repository && before.Branch == now.Branch {
		return
	}
	created := before.HookID != ""
	s.deleteHook(ctx, name, before)
	now.HookID = ""
	if err := s.Store.SetStackHook(ctx, id, *now); err != nil {
		s.Log.Warn("could not store the webhook of a stack", "stack", name, "error", err)
		return
	}
	if !created {
		// A person created the one of before, and has to do the same again.
		return
	}
	secret, err := s.Repositories.HookSecret(*now)
	if err == nil {
		_, _, err = s.createHook(ctx, id, *now, secret)
	}
	if err != nil {
		s.Log.Warn("could not move the webhook of a stack", "stack", name, "error", err)
	}
}
