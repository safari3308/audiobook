package library

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// UploadFunc sends one file to a presigned upload target.
type UploadFunc func(ctx context.Context, up Upload, body io.Reader, size int64) error

// MigrateResult counts what a migration did.
type MigrateResult struct {
	Books  int
	Failed int
}

// Migrate copies every published Book from src to dst through the normal plan, upload and commit steps
// (overwrite on). A Book that fails is reported and skipped; the others continue. publishedAt becomes the
// time of the migration.
func Migrate(ctx context.Context, src, dst Storage, put UploadFunc, log func(format string, args ...any)) (MigrateResult, error) {
	books, err := src.List()
	if err != nil {
		return MigrateResult{}, fmt.Errorf("list source library: %w", err)
	}
	for _, b := range books { // before anything is copied
		info, err := src.Get(b.ID)
		if err != nil {
			return MigrateResult{}, fmt.Errorf("read source library: %w", err)
		}
		if name := storageName(info.AudioStorage); name != "" {
			return MigrateResult{}, fmt.Errorf("the audio of %q is in storage %q: migrate copies one Storage only", b.ID, name)
		}
	}
	// What an unpublish left to delete at the destination would refuse the Books for a while, as deletes of an
	// earlier process. The entries of the source stay with it.
	if d, ok := dst.(interface{ dropRemoved(context.Context) error }); ok && len(books) > 0 {
		if err := d.dropRemoved(ctx); err != nil {
			return MigrateResult{}, fmt.Errorf("destination library: %w", err)
		}
	}
	var res MigrateResult
	for _, b := range books {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := migrateBook(ctx, src, dst, put, b.ID); err != nil {
			res.Failed++
			log("FAIL  %s  %s: %v", b.ID, b.Title, err)
			continue
		}
		res.Books++
		log("OK    %s  %s", b.ID, b.Title)
	}
	return res, nil
}

func migrateBook(ctx context.Context, src, dst Storage, put UploadFunc, id string) error {
	info, err := src.Get(id)
	if err != nil {
		return err
	}
	files := make([]File, len(info.Files))
	for i, f := range info.Files {
		if f.MD5 == "" { // files published by Studio carry one; hash only when it is missing
			sum, err := md5Of(src, id, f.Path)
			if err != nil {
				return fmt.Errorf("read %s: %w", f.Path, err)
			}
			f.MD5 = sum
		}
		files[i] = f
	}
	plan, err := dst.Plan(id, files, true, "")
	if err != nil {
		return err
	}
	bySize := map[string]File{}
	for _, f := range files {
		bySize[f.Path] = f
	}
	for _, path := range plan.Need {
		f := bySize[path]
		rc, err := src.Open(id, path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if up, ok := plan.Uploads[path]; ok {
			err = put(ctx, up, rc, f.Size)
		} else if ds, ok := dst.(*S3Store); ok {
			_, err = ds.main.drv.PutStream(ctx, blobPrefix+f.SHA256, rc, f.Size, f.SHA256, ContentType(f.Path))
			ds.count(1)
		} else {
			err = dst.Put(id, path, f.SHA256, rc)
		}
		_ = rc.Close()
		if err != nil {
			return fmt.Errorf("copy %s: %w", path, err)
		}
	}
	_, err = dst.Commit(id, info.Manifest, files, true, "")
	return err
}

func md5Of(st Storage, id, path string) (string, error) {
	rc, err := st.Open(id, path)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	h := md5.New()
	if _, err := io.Copy(h, rc); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ErrSameStorage is returned when source and destination are the same backend.
var ErrSameStorage = errors.New("source and destination storage must differ")
