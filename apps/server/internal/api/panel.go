package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/upgrade"
)

// PanelVersion is how the version of the panel is.
type PanelVersion struct {
	Version   string     `json:"version" example:"1.1.0" doc:"The one that runs. It is dev for a build that is not a release."`
	Latest    string     `json:"latest" example:"1.2.0" doc:"The last one of the project, or empty when nobody knows it yet."`
	Newer     bool       `json:"newer" doc:"Whether the last one is after the one that runs."`
	CheckedAt *time.Time `json:"checkedAt" doc:"When the panel asked for the last one. Null when it did not yet."`
	Failed    bool       `json:"checkFailed" doc:"Whether nobody answered the last time."`
	Updates   bool       `json:"updates" doc:"Whether the panel can update itself. It is false when the script of the project did not install it."`
	Updating  string     `json:"updating" doc:"The version that is taking the place of this one, or empty."`
	// Problem is not a problem of the API: it is what a program said.
	Problem *PanelUpdateFailure `json:"failure" doc:"The last update, when it did not work. Null when there is nothing to say."`
}

// PanelUpdateFailure is an update that did not work.
type PanelUpdateFailure struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	Detail  string    `json:"detail" doc:"The end of what the script that installs the panel said."`
}

// PanelUpdate is another version of the panel.
type PanelUpdate struct {
	Version  string `json:"version" minLength:"5" maxLength:"20" example:"1.2.0" doc:"A version after the one that runs."`
	Language string `json:"language,omitempty" enum:"en,es" doc:"The language of what the script says when something fails. Without it, English."`
	Force    bool   `json:"force,omitempty" doc:"Updates it also while the panel changes something on its server, which is left in the middle."`
}

// upgradeTime is how long downloading another version can take.
const upgradeTime = 10 * time.Minute

func panelVersionOf(state upgrade.State) PanelVersion {
	out := PanelVersion{
		Version: state.Version, Latest: state.Latest.Version, Newer: state.Newer, Failed: state.Latest.Failed, Updates: state.ByButton, Updating: state.Upgrading,
	}
	if at := state.Latest.CheckedAt; !at.IsZero() {
		out.CheckedAt = &at
	}
	if state.Failure != nil {
		out.Problem = &PanelUpdateFailure{Version: state.Failure.Version, At: state.Failure.At, Detail: state.Failure.Detail}
	}
	return out
}

func upgradeError(err error) error {
	switch {
	case errors.Is(err, upgrade.ErrNotNewer):
		return spec.Invalid("version", "not_newer", "it has to be a version after the one that runs")
	case errors.Is(err, upgrade.ErrByHand):
		return spec.Conflict("panel.by_hand", "the script of the project did not install this panel, so it is updated in the way that it was installed")
	case errors.Is(err, upgrade.ErrRunning):
		return spec.Conflict("panel.updating", "another update of the panel is running")
	}
	return dockerError(err, kindImage)
}

func registerPanel(reg *spec.Registry, deps Dependencies) {
	manage := string(rbac.SettingsManage)

	spec.Handle(reg, spec.Operation{
		ID: "panel.version", Method: http.MethodGet, Path: "/panel/version", Tag: tagMeta, Permission: manage,
		Summary:     "Says whether there is another version of the panel, and how its last update went.",
		Description: "The panel asks GitHub for the last version once a day. This only says what it knows.",
	}, func(ctx context.Context, _ *struct{}) (PanelVersion, error) {
		state, err := deps.Upgrade.State(ctx)
		return panelVersionOf(state), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "panel.check", Method: http.MethodPost, Path: "/panel/version/check", Tag: tagMeta, Permission: manage, ReadOnly: true, Timeout: time.Minute,
		Summary: "Asks now for the last version of the panel.",
	}, func(ctx context.Context, _ *struct{}) (PanelVersion, error) {
		state, err := deps.Upgrade.Check(ctx)
		return panelVersionOf(state), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "panel.update", Method: http.MethodPost, Path: "/panel/update", Tag: tagMeta, Permission: manage, Timeout: upgradeTime,
		Summary: "Updates the panel.",
		Description: "It downloads the image of the version, and runs the script that installs the panel on its server, which that image has. " +
			"It answers when the script starts: the panel stops for a moment, and `panel.version` says how it went. The applications do not stop. " +
			"When the new version does not start, the script puts back the one of before with its data. " +
			"A panel that the script did not install answers with the code `panel.by_hand`. While something changes on the server of the panel, it is `server.busy`.",
	}, func(ctx context.Context, in *struct{ Body PanelUpdate }) (spec.None, error) {
		language := in.Body.Language
		if language == "" {
			language = "en"
		}
		err := deps.Upgrade.Start(ctx, in.Body.Version, language, in.Body.Force)
		deps.audit(ctx, "panel.update", "version", in.Body.Version, "force", in.Body.Force, "failed", err != nil)
		return spec.None{}, upgradeError(err)
	})
}
