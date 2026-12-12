package video

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/google/uuid"
)

func (j *Jobs) folder(owner, id string, create bool) (string, error) {
	if owner == "" || owner == "." || owner == ".." || strings.ContainsAny(owner, "/\\\x00") {
		return "", renderUnavailable()
	}
	u, err := uuid.Parse(id)
	if err != nil || u.String() != id {
		return "", renderUnavailable()
	}
	relative := filepath.Join("native-galgame-output", owner, id)
	root, err := os.OpenRoot(j.root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if create {
		if err := root.MkdirAll(relative, 0700); err != nil {
			return "", err
		}
	}
	path := filepath.Join(j.root, relative)
	if _, err := os.Lstat(path); err != nil {
		return "", err
	}
	if _, err := privatefile.CheckRoot(path); err != nil {
		return "", err
	}
	return path, nil
}

// The renderer and engine recovery have verified the open file. Persist that
// exact inode without replacing a previously sealed movie or copying it.
func sealArtifact(ctx context.Context, dir string, artifact *Artifact) error {
	target := filepath.Join(dir, "output.mp4")
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := artifact.File.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != artifact.Bytes {
		return renderUnavailable()
	}
	sourcePath := filepath.Join(artifact.directory, "output.mp4")
	sourceInfo, err := os.Lstat(sourcePath)
	if err != nil || !sourceInfo.Mode().IsRegular() || !os.SameFile(info, sourceInfo) {
		return renderUnavailable()
	}
	existing, statError := os.Lstat(target)
	if statError == nil {
		if !existing.Mode().IsRegular() || !os.SameFile(info, existing) {
			return fault.New(503, "render_output_unconfirmed", "本地成片已有待核对原件，未覆盖")
		}
	} else if !os.IsNotExist(statError) {
		return statError
	} else {
		if err := os.Link(sourcePath, target); err != nil {
			return err
		}
	}
	linked, err := os.Lstat(target)
	if err != nil || !linked.Mode().IsRegular() || !os.SameFile(info, linked) {
		return renderUnavailable()
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func openSealedMovie(ctx context.Context, dir string, media SealedMedia) (*os.File, error) {
	return openVerifiedOutput(ctx, dir, "output.mp4", media.Bytes, media.SHA)
}

func verifySealedMovie(ctx context.Context, dir string, media SealedMedia) error {
	file, err := openSealedMovie(ctx, dir, media)
	if err != nil {
		return err
	}
	return file.Close()
}

// Names are chosen by the caller, never taken from a receipt. Return a
// verified, rewound descriptor so consumers do not reopen a path after hashing.
func openVerifiedOutput(ctx context.Context, dir, name string, size int64, digest string) (*os.File, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != size {
		file.Close()
		return nil, renderUnavailable()
	}
	hash := sha256.New()
	if _, err := io.CopyBuffer(hash, renderContextReader{ctx, file}, make([]byte, 128<<10)); err != nil {
		file.Close()
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		file.Close()
		return nil, renderUnavailable()
	}
	if _, err := file.Seek(0, 0); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func (j *Jobs) releaseFiles(job LocalJob) error {
	dir, err := j.folder(job.Owner, job.ID, false)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Remove("output.mp4")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return root.RemoveAll("work")
}
