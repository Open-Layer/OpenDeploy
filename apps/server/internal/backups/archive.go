package backups

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/s3"
)

const archiveSuffix = ".tar.gz"

// bucket is a place that speaks S3. It has an archive of each part of a copy,
// which goes through the panel.
type bucket struct {
	client *s3.Client
	// base is the start of the names of its files.
	base string
}

func openBucket(place target) (*bucket, error) {
	client, err := s3.New(s3.Config{Endpoint: place.Address, Region: place.Region, Bucket: place.Area, AccessKey: place.Username, SecretKey: place.secret})
	if err != nil {
		return nil, err
	}
	return &bucket{client: client, base: folderOf(place.Path)}, nil
}

func (b *bucket) repeats() bool { return false }
func (b *bucket) close()        { b.client.Close() }

// The containers of the volumes do not reach the place: the panel does.
func (b *bucket) needs() docker.CopierSpec                   { return docker.CopierSpec{} }
func (b *bucket) ready(context.Context, docker.Copier) error { return nil }

// Every copy has a folder that nothing used.
func (b *bucket) begin(context.Context, send) error { return nil }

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
	return Found{Owners: ownersReal, keeps: ownersReal}, err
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

// counter counts what goes through it, and does not let it go faster than
// limit, in bytes each second, unless it is zero.
type counter struct {
	from    io.Reader
	n       int64
	limit   int64
	started time.Time
	each    func(n int64)
}

func (c *counter) Read(p []byte) (int, error) {
	if c.limit > 0 {
		if c.started.IsZero() {
			c.started = time.Now()
		}
		if ahead := time.Duration(float64(c.n)/float64(c.limit)*float64(time.Second)) - time.Since(c.started); ahead > 0 {
			time.Sleep(min(ahead, time.Second))
		}
		p = p[:min(int64(len(p)), max(1024, c.limit/10))]
	}
	n, err := c.from.Read(p)
	c.n += int64(n)
	if c.each != nil {
		c.each(c.n)
	}
	return n, err
}

// packed compresses what comes, while somebody reads it.
func packed(content io.Reader) *io.PipeReader {
	r, w := io.Pipe()
	go func() {
		// The first level is much faster, and almost as small.
		z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		_, err := io.Copy(z, content)
		_ = w.CloseWithError(errors.Join(err, z.Close()))
	}()
	return r
}

func (b *bucket) send(ctx context.Context, s send, p part, from docker.Copier, folder string, progress reporter) (sent, error) {
	content, err := from.Archive(ctx, folder)
	if err != nil {
		return sent{}, err
	}
	plain := &counter{from: content, each: func(n int64) { progress(n, percentOf(n, p.size)) }}
	archive := packed(plain)
	moved, err := b.client.Upload(ctx, b.name(s.folder, s.stamp, p.path+archiveSuffix), &counter{from: archive, limit: int64(s.bandwidth) << 10}, p.size)
	// The one that compresses ends before the panel uses its counter.
	_ = archive.Close()
	_ = content.Close()
	return sent{size: plain.n, moved: moved}, err
}

// percentOf says how much of the whole is ready. An archive is somewhat larger
// than its files.
func percentOf(done, total int64) int {
	if total <= 0 {
		return -1
	}
	return int(min(99, done*100/total))
}

func (b *bucket) finish(ctx context.Context, s send, manifest []byte) error {
	return b.client.Put(ctx, b.name(s.folder, s.stamp, manifestName), manifest)
}

func (b *bucket) manifest(ctx context.Context, folder, stamp string) ([]byte, error) {
	return b.small(ctx, b.name(folder, stamp, manifestName))
}

func (b *bucket) fetch(ctx context.Context, folder, stamp string, p part, into docker.Copier, path string, progress reporter) (sent, error) {
	content, err := b.client.Get(ctx, b.name(folder, stamp, p.path+archiveSuffix))
	if err != nil {
		return sent{}, err
	}
	defer func() { _ = content.Close() }()
	moved := &counter{from: content}
	plain, err := gzip.NewReader(moved)
	if err != nil {
		return sent{}, problem(problemStrange, "the archive of the copy cannot be read")
	}
	// What the folder has goes away only when the archive is there.
	if err := (&rsync{}).run(ctx, into, how{}, "-r", "--delete", emptyFolder, path+"/"); err != nil {
		return sent{}, err
	}
	whole := &counter{from: plain, each: func(n int64) { progress(n, percentOf(n, p.size)) }}
	archive := bufio.NewReaderSize(whole, topSize)
	top := topOf(archive)
	if err := into.Extract(ctx, path, archive); err != nil {
		return sent{size: whole.n, moved: moved.n}, err
	}
	if top != nil {
		// Docker writes everything that is inside of the folder, and not its own
		// owner and mode. Without them, an application that is not root could not
		// write in its volume.
		err := (&rsync{}).run(ctx, into, how{}, "-dpog", "--numeric-ids", fmt.Sprintf("--chown=%d:%d", top.Uid, top.Gid), fmt.Sprintf("--chmod=D%04o", top.Mode&0o7777), emptyFolder, path+"/")
		if err != nil {
			return sent{size: whole.n, moved: moved.n}, err
		}
	}
	// Docker stops at the end of the archive, and the sum of the file is after
	// it.
	_, err = io.Copy(io.Discard, whole)
	return sent{size: whole.n, moved: moved.n}, err
}

// topSize is where the description of the main folder has to be.
const topSize = 64 << 10

// topOf reads what an archive says about its main folder, which goes first, and
// leaves the archive as it was. It is nil when the archive does not say it.
func topOf(archive *bufio.Reader) *tar.Header {
	start, _ := archive.Peek(topSize)
	header, err := tar.NewReader(bytes.NewReader(start)).Next()
	if err != nil || header.Typeflag != tar.TypeDir || path.Clean(header.Name) != "." || header.Uid < 0 || header.Gid < 0 {
		return nil
	}
	return header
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
