package api

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/source"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
)

// UploadedCode is code that somebody uploaded, for an application that is not in
// a repository.
type UploadedCode struct {
	Hash       string   `json:"hash" doc:"What identifies it, as repository.code of a stack. The same files have the same one."`
	Files      int      `json:"files" doc:"How many files it has."`
	Size       int64    `json:"size" doc:"How many bytes they add up to."`
	Paths      []string `json:"paths" doc:"The paths of the files, in order. Only the first 1000, or fewer when they are very long."`
	Folders    []string `json:"folders" doc:"The ones that are inside of the folder of the question, or of the main one. As many as the paths."`
	Compose    string   `json:"compose" doc:"The name of the Compose file of that folder. Empty when it has none."`
	Dockerfile bool     `json:"dockerfile"`
	Ports      []int    `json:"ports" doc:"The ones that its Dockerfile exposes."`
	Language   string   `json:"language" enum:",go,python,ruby,php,java,scala,node,dotnet" doc:"What the application is written in, by its files. Empty when the panel does not recognize it."`
	Builders   []string `json:"builders" doc:"The ones that can build it without a Dockerfile, by the names of its files, with the best one first: railpack and heroku. They are for the builder of the repository of a stack. Empty when the panel recognizes nothing."`
}

// CodeFile is a file of an application.
type CodeFile struct {
	Path       string `json:"path" minLength:"1" maxLength:"4000" example:"src/main.py" doc:"From the main folder."`
	Content    string `json:"content,omitempty" maxLength:"800000" doc:"Its text, or its bytes in base64. Without it, the file is empty."`
	Base64     bool   `json:"base64,omitempty" doc:"Whether the content is in base64."`
	Executable bool   `json:"executable,omitempty"`
}

// CodeChange is what new code has.
type CodeChange struct {
	Base   string     `json:"base,omitempty" pattern:"^([0-9a-f]{64})?$" doc:"The hash of the code that these files change. The rest of its files stay. Without it, the code only has the files of the request."`
	Files  []CodeFile `json:"files,omitempty" maxItems:"500" doc:"The files that are new or have another content. A request has up to 1 MiB: with more, use the answer of one as the base of the next one."`
	Remove []string   `json:"remove,omitempty" maxItems:"500" doc:"The files and the folders of the base that go away."`
}

// CodeContent is what a file of the code has.
type CodeContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Base64  bool   `json:"base64" doc:"Whether it is not a text, so the content is in base64."`
}

const (
	// uploadTime is how long somebody has to upload the code.
	uploadTime = 15 * time.Minute
	// maxShown is how many paths an answer has, and maxShownText how much they
	// add up to.
	maxShown     = 1000
	maxShownText = 256 << 10
)

// shown returns the first paths of a list, for an answer.
func shown(paths []string) []string {
	total := 0
	for i, path := range paths {
		if total += len(path); i == maxShown || total > maxShownText {
			paths = paths[:i]
			break
		}
	}
	return list(slices.Clone(paths))
}

func uploadedOf(ctx context.Context, code uploads.Code, folder string) (UploadedCode, error) {
	look, err := uploads.Look(ctx, code.Code, folder)
	if err != nil {
		return UploadedCode{}, err
	}
	paths := code.Files()
	return UploadedCode{
		Hash: code.Hash, Files: len(paths), Size: code.Size(), Paths: shown(paths), Folders: shown(look.Folders),
		Compose: look.Compose, Dockerfile: look.Dockerfile, Ports: append([]int{}, look.Ports...), Language: look.Language, Builders: append([]string{}, look.Builders...),
	}, nil
}

func registerCode(reg *spec.Registry) {
	write := string(rbac.ResourcesWrite)

	// stored deletes the code that nobody uses, and describes the new one.
	stored := func(ctx context.Context, code uploads.Code, err error) (UploadedCode, error) {
		if err != nil {
			return UploadedCode{}, err
		}
		note(ctx, "code", code.Hash)
		on(ctx).Stacks.CleanUploads(context.WithoutCancel(ctx))
		return uploadedOf(ctx, code, "")
	}

	spec.Upload(reg, spec.Operation{
		ID: "code.upload", Method: http.MethodPost, Path: onServer + "/code", Tag: tagCode, Permission: write, Status: http.StatusCreated, Timeout: uploadTime,
		Summary: "Receives the code of an application, as a .zip or a .tar.gz file.",
		Description: "It deploys nothing: create or change a stack with the hash in `repository.code`. " +
			"When everything is inside of one folder, that folder is the main one. The history of Git and what a system adds to an archive are left out. " +
			"The panel deletes the code that no stack uses after a day.",
	}, uploads.MaxSize, func(ctx context.Context, _ *struct{}, file io.Reader) (UploadedCode, error) {
		code, err := on(ctx).Stacks.Uploads.Receive(ctx, on(ctx).ID, file)
		return stored(ctx, code, err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "code.write", Method: http.MethodPost, Path: onServer + "/code/files", Tag: tagCode, Permission: write, Status: http.StatusCreated, Timeout: time.Minute,
		Summary: "Writes the code of an application file by file, or changes some files of another one.",
		Description: "The code of the base does not change: the answer has the hash of the new one. " +
			"It deploys nothing: create or change a stack with the hash in `repository.code`.",
	}, func(ctx context.Context, in *struct{ Body CodeChange }) (UploadedCode, error) {
		files := make([]source.File, 0, len(in.Body.Files))
		for _, file := range in.Body.Files {
			content := []byte(file.Content)
			if file.Base64 {
				var err error
				if content, err = base64.StdEncoding.DecodeString(file.Content); err != nil {
					return UploadedCode{}, spec.Invalid("files", "invalid_format", "the content of "+file.Path+" is not in base64")
				}
			}
			files = append(files, source.File{Path: file.Path, Content: content, Executable: file.Executable})
		}
		code, err := on(ctx).Stacks.Uploads.Change(ctx, on(ctx).ID, in.Body.Base, files, in.Body.Remove)
		return stored(ctx, code, err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "code.get", Method: http.MethodGet, Path: onServer + "/code/{hash}", Tag: tagCode, Permission: write, Timeout: time.Minute,
		Summary: "Says what the code that somebody uploaded has, to deploy it.",
	}, func(ctx context.Context, in *struct {
		Hash   string `path:"hash" pattern:"^[0-9a-f]{64}$" doc:"The hash of the code. The one of a stack is in the commit of its releases."`
		Folder string `query:"folder" maxLength:"255" doc:"The folder of the application. Without it, the main one."`
	}) (UploadedCode, error) {
		var out UploadedCode
		err := on(ctx).Stacks.Uploads.Use(ctx, on(ctx).ID, in.Hash, func(code *source.Code) (err error) {
			out, err = uploadedOf(ctx, uploads.Code{Hash: in.Hash, Code: code}, in.Folder)
			return err
		})
		return out, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "code.read", Method: http.MethodGet, Path: onServer + "/code/{hash}/file", Tag: tagCode, Permission: write, Timeout: time.Minute,
		Summary: "Reads a file of the code that somebody uploaded, of up to 256 KiB.",
	}, func(ctx context.Context, in *struct {
		Hash string `path:"hash" pattern:"^[0-9a-f]{64}$" doc:"The hash of the code."`
		Path string `query:"path" required:"true" minLength:"1" maxLength:"4000" doc:"The path of the file, from the main folder."`
	}) (CodeContent, error) {
		var text string
		err := on(ctx).Stacks.Uploads.Use(ctx, on(ctx).ID, in.Hash, func(code *source.Code) error {
			content, found, err := code.Text(ctx, in.Path)
			if errors.Is(err, source.ErrTooLarge) {
				return spec.NewError(http.StatusUnprocessableEntity, "code.too_large", "the file has more than 256 KiB")
			}
			if err == nil && !found {
				err = source.ErrNoFile
			}
			text = content
			return uploads.Explain(err)
		})
		if err != nil {
			return CodeContent{}, err
		}
		out := CodeContent{Path: in.Path, Content: text}
		if !utf8.ValidString(text) || strings.Contains(text, "\x00") {
			out.Content, out.Base64 = base64.StdEncoding.EncodeToString([]byte(text)), true
		}
		return out, nil
	})
}
