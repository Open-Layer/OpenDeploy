package docker

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/source"
)

// railpackImage looks at the code and says how to build it. It has a digest, so
// nobody can give the name to another image.
const railpackImage = "ghcr.io/railwayapp/railpack-frontend:v0.46.2@sha256:89ecf01c32063c9b554e775e6dd47e35bc27f8645edb00350d6ed1caf0585a0a"

const (
	// railpackUser is who looks at the code. The image has no user for it.
	railpackUser = 1000
	railpackSaid = "/tmp/plan.json"
	railpackWhy  = "/tmp/info.json"
	// maxPlan is the longest plan that the panel reads.
	maxPlan = 8 << 20
)

// buildWithRailpack looks at the code with Railpack, writes a Dockerfile with
// what it says, and builds it as any other one.
func (c *Client) buildWithRailpack(ctx context.Context, spec BuildSpec, options ChangeOptions, write func(string)) error {
	if err := c.have(ctx, spec, railpackImage, options, write); err != nil {
		return err
	}
	plan, code, err := c.railpackPlan(ctx, spec, write)
	if err != nil {
		return err
	}
	var made railpackBuild
	ignored, err := source.ReadIgnore(strings.Join(plan.Exclude, "\n"))
	if err == nil {
		maps.DeleteFunc(code, func(name string, _ bool) bool { return ignored.LeavesOut(name) })
		made, err = plan.dockerfile(code, slices.Collect(maps.Keys(spec.Args)))
	}
	if err != nil {
		write("ERROR: " + strings.TrimPrefix(err.Error(), ErrBuild.Error()+": ") + "\n")
		return err
	}
	theirs := spec.Code
	spec.Dockerfile, spec.Bases = railpackDockerfile, made.images
	spec.Code = func(ctx context.Context, out io.Writer, uid, gid int) error {
		files := tar.NewWriter(out)
		for _, file := range append([]railpackAsset{{name: railpackDockerfile, text: made.dockerfile, mode: 0o644}}, made.assets...) {
			if err := files.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: file.name, Mode: file.mode, Size: int64(len(file.text)), Uid: uid, Gid: gid}); err != nil {
				return err
			}
			if _, err := io.WriteString(files, file.text); err != nil {
				return err
			}
		}
		return moveCode(ctx, files, theirs, railpackCode, uid, gid, func(name string, _ bool) bool { return !ignored.LeavesOut(name) })
	}
	return c.buildWithDockerfile(ctx, spec, options, write)
}

// moveCode writes the code inside of a folder. keep says which files go.
func moveCode(ctx context.Context, files *tar.Writer, code func(context.Context, io.Writer, int, int) error, folder string, uid, gid int, keep func(name string, isFolder bool) bool) error {
	// It exists also when no file goes.
	if err := files.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder + "/", Mode: 0o755, Uid: uid, Gid: gid}); err != nil {
		return err
	}
	reader, writer := io.Pipe()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { _ = writer.CloseWithError(code(ctx, writer, uid, gid)) }()
	defer func() { _ = reader.Close() }()
	in := tar.NewReader(reader)
	for {
		header, err := in.Next()
		if errors.Is(err, io.EOF) {
			return files.Close()
		}
		if err != nil {
			return err
		}
		name := path.Join("/", header.Name)[1:]
		if name == "" || !keep(name, header.Typeflag == tar.TypeDir) {
			continue
		}
		header.Name = folder + "/" + name
		if header.Typeflag == tar.TypeDir {
			header.Name += "/"
		}
		if err := files.WriteHeader(header); err != nil {
			return err
		}
		if _, err := io.Copy(files, in); err != nil {
			return err
		}
	}
}

// railpackPlan asks Railpack how to build some code, and returns also what the
// code has: each path, and whether it is a folder.
//
// Railpack reads the files of the code that choose the version of each program,
// and one of them can run commands. So it is in a container with nothing of the
// server: no volume, no socket and no permission. It needs the Internet to look
// for those versions.
func (c *Client) railpackPlan(ctx context.Context, spec BuildSpec, write func(string)) (railpackPlan, map[string]bool, error) {
	var plan railpackPlan
	folder := "src/app"
	if spec.App != ".." && plainFolder.MatchString(spec.App) && !strings.Contains(spec.App, "/") {
		folder = "src/" + spec.App
	}
	command := []string{"prepare", "/" + folder, "--plan-out", railpackSaid, "--info-out", railpackWhy}
	if !spec.OwnCommand {
		command = append(command, "--error-missing-start")
	}
	config := &container.Config{
		Image: railpackImage, Entrypoint: []string{"/railpack"}, User: strconv.Itoa(railpackUser) + ":" + strconv.Itoa(railpackUser), WorkingDir: "/tmp",
		Env: []string{"HOME=/tmp"},
	}
	for _, name := range slices.Sorted(maps.Keys(spec.Args)) {
		// With the name alone, it takes the value from its own environment.
		command = append(command, "--env", name)
		config.Env = append(config.Env, name+"="+spec.Args[name])
	}
	config.Cmd, config.Labels = command, map[string]string{buildLabel: spec.Stack}
	created, err := c.create(ctx, blueprint{
		name: buildVolumes + randomSuffix() + randomSuffix() + "-railpack", config: config,
		host: &container.HostConfig{
			SecurityOpt: []string{"no-new-privileges"}, CapDrop: []string{"ALL"},
			LogConfig: container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "16m", "max-file": "1"}},
		},
	})
	if err != nil {
		return plan, nil, err
	}
	defer func() {
		ctx, cancel := detached(ctx, cleanTime)
		defer cancel()
		c.discard(ctx, created.ID)
	}()

	code := map[string]bool{}
	err = c.putCode(ctx, created.ID, "/", func(ctx context.Context, out io.Writer, uid, gid int) error {
		return moveCode(ctx, tar.NewWriter(out), spec.Code, folder, uid, gid, func(name string, isFolder bool) bool {
			code[name] = isFolder
			for above := path.Dir(name); above != "."; above = path.Dir(above) {
				code[above] = true
			}
			return true
		})
	}, railpackUser, railpackUser)
	if err != nil {
		return plan, nil, err
	}
	ended, err := c.runToEnd(ctx, created.ID, write)
	if err != nil {
		return plan, nil, err
	}
	if ended != 0 {
		return plan, nil, c.railpackProblem(ctx, created.ID, ended)
	}
	content, err := c.readFile(ctx, created.ID, railpackSaid, maxPlan)
	if err != nil {
		return plan, nil, err
	}
	if err := json.Unmarshal(content, &plan); err != nil {
		return plan, nil, planProblem("cannot be read: %v", err)
	}
	return plan, code, nil
}

// railpackProblem says why Railpack has no plan. The log already has its words.
func (c *Client) railpackProblem(ctx context.Context, id string, ended int64) error {
	var said struct {
		Logs []struct {
			Level string
			Msg   string
		} `json:"logs"`
	}
	// Without the file, it stopped before looking at the code.
	if content, err := c.readFile(ctx, id, railpackWhy, maxPlan); err == nil {
		_ = json.Unmarshal(content, &said)
	}
	for _, line := range said.Logs {
		switch text := strings.ToLower(line.Msg); {
		case line.Level != "error":
		case strings.HasPrefix(text, "railpack could not determine how to build"):
			return ErrUnknownCode
		case strings.HasPrefix(text, "no start command"):
			return ErrNoStart
		}
	}
	return fmt.Errorf("%w: Railpack ended with the code %d", ErrBuild, ended)
}
