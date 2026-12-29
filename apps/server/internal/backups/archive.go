package backups

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"path"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/s3"
)

// bucket is a place that speaks S3. Only the panel reaches it.
type bucket struct {
	client *s3.Client
	// base is the start of the names of its files.
	base string
}

func openBucket(place target) (*bucket, error) {
	client, err := s3.New(s3.Config{Endpoint: place.Address, Region: place.Region, Bucket: place.Area, AccessKey: place.Username, SecretKey: place.secret, Flags: place.Flags})
	if err != nil {
		return nil, err
	}
	return &bucket{client: client, base: folderOf(place.Path)}, nil
}

func (b *bucket) close() { b.client.Close() }

func (b *bucket) name(folder, stamp, file string) string {
	return b.base + path.Join(folder, stamp, file)
}

func (b *bucket) check(ctx context.Context) (Found, error) {
	name := b.base + "opendeploy-test-" + strings.ToLower(rand.Text()[:12])
	if err := b.client.Put(ctx, name, []byte(probeText)); err != nil {
		return Found{}, err
	}
	content, err := b.small(ctx, name)
	if err == nil && string(content) != probeText {
		err = problem(problemStrange, "the file of the test did not come back")
	}
	if err == nil {
		// A copy is found by its name.
		seen := false
		err = b.client.List(ctx, name, func(s3.Object) error { seen = true; return nil })
		if err == nil && !seen {
			err = problem(problemStrange, "the storage does not list its files")
		}
	}
	if failed := b.client.Delete(context.WithoutCancel(ctx), name); err == nil {
		err = failed
	}
	return Found{keeps: ownersReal}, err
}

// small reads a whole file.
func (b *bucket) small(ctx context.Context, name string) ([]byte, error) {
	content, err := b.client.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = content.Close() }()
	out, err := io.ReadAll(io.LimitReader(content, maxManifest+1))
	if err == nil && len(out) > maxManifest {
		err = problem(problemStrange, "the file of the copy is too large")
	}
	return out, err
}

func (b *bucket) store(ctx context.Context, s send, pack func(io.Writer) ([]byte, error), _ reporter) (int64, error) {
	var (
		description []byte
		moved       int64
	)
	err := passed(func(out io.Writer) (err error) {
		description, err = pack(out)
		return err
	}, func(content io.Reader) (err error) {
		moved, err = b.client.Upload(ctx, b.name(s.folder, s.stamp, archiveName), content, s.expected)
		return err
	})
	if err != nil {
		return moved, err
	}
	return moved, b.client.Put(ctx, b.name(s.folder, s.stamp, manifestName), description)
}

func (b *bucket) manifest(ctx context.Context, folder, stamp string) ([]byte, error) {
	return b.small(ctx, b.name(folder, stamp, manifestName))
}

func (b *bucket) archive(ctx context.Context, folder, stamp string, _ reporter) (io.ReadCloser, error) {
	return b.client.Get(ctx, b.name(folder, stamp, archiveName))
}

// old has an archive for each volume.
func (b *bucket) old(ctx context.Context, folder, stamp, volume string, _ reporter) (io.ReadCloser, error) {
	content, err := b.client.Get(ctx, b.name(folder, stamp, volumesFolder+"/"+volume+".tar.gz"))
	if err != nil {
		return nil, err
	}
	plain, err := gzip.NewReader(content)
	if err != nil {
		_ = content.Close()
		return nil, problem(problemStrange, "the archive of the copy cannot be read")
	}
	return struct {
		io.Reader
		io.Closer
	}{plain, content}, nil
}

func (b *bucket) remove(ctx context.Context, folder string, stamps []string) error {
	for _, stamp := range stamps {
		// Without this one, the copy is not complete.
		if err := b.client.Delete(ctx, b.name(folder, stamp, manifestName)); err != nil {
			return err
		}
		// The storage can have any number of files there, so it goes by parts.
		for range maxSeen / maxFound {
			var names []string
			err := b.client.List(ctx, b.name(folder, stamp, "")+"/", func(o s3.Object) error {
				if names = append(names, o.Key); len(names) == maxFound {
					return errEnough
				}
				return nil
			})
			if err != nil && !errors.Is(err, errEnough) {
				return err
			}
			for _, name := range names {
				if err := b.client.Delete(ctx, name); err != nil {
					return err
				}
			}
			if err == nil {
				break
			}
		}
	}
	return nil
}

// errEnough ends a list that has more than what the panel needs.
var errEnough = errors.New("backups: it is enough")

func (b *bucket) find(ctx context.Context, each func(found) error) error {
	var (
		out  []found
		seen int
		size int64
	)
	err := b.client.List(ctx, b.base, func(o s3.Object) error {
		if seen++; seen > maxSeen || len(out) == maxFound {
			return errEnough
		}
		if copied, ok := locate(strings.TrimPrefix(o.Key, b.base)); ok && o.Size <= maxManifest && size+o.Size <= maxFoundSize {
			out, size = append(out, copied), size+o.Size
		}
		return nil
	})
	if err != nil && !errors.Is(err, errEnough) {
		return err
	}
	for _, copied := range out {
		if copied.manifest, err = b.small(ctx, b.name(copied.folder, copied.stamp, manifestName)); err != nil {
			return err
		}
		if err := each(copied); err != nil {
			return err
		}
	}
	return nil
}
