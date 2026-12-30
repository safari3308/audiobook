package hosting

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/server/web"
)

// blobUploader is implemented by library.S3Store to receive signed uploads through Hosting
// for Storage drivers that do not implement storage.SignedURLs.
type blobUploader interface {
	PutBlob(ctx context.Context, name, sha256Hex string, body io.Reader, size int64, contentType string) error
}

// registerHostingUpload adds PUT /api/storage/v1/{name}/blobs/{sha256} for signed uploads.
// Authentication is the constant-time HMAC signature with expiry (never cookies or bearer tokens,
// because Studio sends no Authorization header to upload URLs from a plan).
func registerHostingUpload(mux *http.ServeMux, lib library.Storage, signer *library.HMACSigner) {
	up, ok := lib.(blobUploader)
	if !ok || signer == nil {
		return
	}
	mux.HandleFunc("PUT "+library.UploadRoutePrefix+"{name}/blobs/{sha256}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		verified, err := signer.Verify(r.PathValue("name"), r.PathValue("sha256"), r.URL.Query())
		if err != nil {
			web.WriteError(w, http.StatusForbidden, "invalid or expired upload URL")
			return
		}
		if ct := r.Header.Get("Content-Type"); ct != "" && ct != verified.ContentType {
			web.WriteError(w, http.StatusBadRequest, "content type does not match upload URL")
			return
		}
		if r.ContentLength >= 0 && r.ContentLength != verified.Size {
			web.WriteError(w, http.StatusBadRequest, "content length does not match upload URL")
			return
		}
		body := http.MaxBytesReader(w, r.Body, verified.Size+1)
		err = up.PutBlob(r.Context(), verified.StorageName, verified.SHA256, body, verified.Size, verified.ContentType)
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			web.WriteError(w, http.StatusRequestEntityTooLarge, "the upload is larger than declared")
		case errors.Is(err, library.ErrUnsupported):
			web.WriteError(w, http.StatusBadRequest, "this storage takes uploads directly")
		case errors.Is(err, library.ErrStorageUnconfigured):
			web.WriteError(w, http.StatusNotFound, "unknown storage")
		case err != nil:
			writeLibraryError(w, err)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
		if err != nil && !errors.Is(err, library.ErrInvalid) && !errors.Is(err, library.ErrUnsupported) && !errors.Is(err, library.ErrStorageUnconfigured) {
			var se *library.StorageError
			if !errors.As(err, &se) {
				log.Printf("hosting upload: %v", err)
			}
		}
	})
}
