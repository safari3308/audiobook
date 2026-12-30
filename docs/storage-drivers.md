# Storage Drivers

Hosting reaches every **Storage** kind through one internal Go interface defined in `internal/storage` (ADR-0015). Drivers are compiled into the Hosting binary; loading drivers from outside the binary at run time is not supported.

Retry, slow-delete, doubtful-delete, cleanup, `library.json` ownership, and **Move Audio** policies stay in `internal/library`, not in drivers.

## Packages

| Package | Role |
| :-- | :-- |
| `internal/storage` | `Driver` interface, optional interfaces, errors, `Range`, `Object`, key/hash helpers, `Kind` registry |
| `internal/storage/s3` | S3-compatible object storage driver (`KindID = "s3"`), implements `SignedURLs` |
| `internal/storage/folder` | Confined local directory driver (`KindID = "folder"`), implements `FreeSpace` |
| `internal/storage/drivertest` | Shared compliance suite (`drivertest.Run`) every driver must pass |

## Core Interface: `storage.Driver`

Every driver implements:

```go
type Driver interface {
    Kind() string
    List(ctx context.Context, prefix string, fn func(page []Object) error) error
    Open(ctx context.Context, key string, r *Range) (io.ReadCloser, Object, error)
    Put(ctx context.Context, key string, data []byte, contentType string) error
    PutStream(ctx context.Context, key string, r io.Reader, size int64, sha256Hex, contentType string) (Object, error)
    Delete(ctx context.Context, key string) error
    Check(ctx context.Context) error
}
```

Key contract rules:

- **Keys and prefixes:** Validate keys with `storage.ValidKey` and listing prefixes with `storage.ValidPrefix`. Reject empty keys, leading/trailing slashes (single trailing slash allowed on prefixes), backslashes, null bytes, empty segments, and `.` / `..` segments with `ErrInvalidKey`.
- **`List`:** Calls `fn` once per non-empty page of `Object{Key, Size, MD5, LastModified}`. `MD5` is lowercase hex without quotes. Empty matches call `fn` zero times and return `nil`. Returning an error from `fn` stops iteration and returns that error **unwrapped/unmapped**. Callers must not assume a fixed page size. `storage.ListAll` collects all pages when needed.
- **`Open`:** When `r` is non-nil, reads only the inclusive byte range `[Start, End]` (`End < 0` reads to the end; `End >= Size` clamps to `Size - 1`). Use `r.Resolve(size)` for consistent validation. The returned `Object.Size` is always the **full** object size, not the slice length. Missing objects return `ErrNotFound`; invalid or out-of-bounds ranges (including any range on a 0-byte object) return `ErrInvalidRange`.
- **`Put`:** Stores small objects atomically. Empty `contentType` defaults to `"application/octet-stream"`.
- **`PutStream`:** Reads exactly `size` bytes from `r`, verifies `sha256Hex` (64 lowercase hex chars via `storage.ValidSHA256`), and commits atomically. On wrong size (too short or too long), SHA-256 mismatch, negative size, or invalid hash, it refuses the write with `ErrRefusedContent` and leaves any existing object at `key` untouched.
- **`Delete`:** Removes `key`. Deleting a missing key returns `nil`.
- **`Check`:** Verifies connectivity and writes, reads back, verifies, and deletes a random probe object under `storage.CheckPrefix` (`"_check/"`). On failure, returns `*storage.CheckError{Step, Err}` where `Step` is one of `CheckStepConnect`, `CheckStepWrite`, `CheckStepRead`, or `CheckStepDelete`. No probe object may remain behind.

## Errors

Drivers return errors matching these sentinels (`errors.Is`):

| Sentinel | Meaning |
| :-- | :-- |
| `ErrNotFound` | Object (or bucket) does not exist |
| `ErrRefusedContent` | Size/SHA-256 mismatch or invalid content parameters |
| `ErrUnavailable` | Network, timeout, disk I/O, or transient failure (wrap `ctx.Err()` to preserve cancellation) |
| `ErrAccessDenied` | Bad credentials, permission denied, refused symlink escape |
| `ErrInvalidRange` | Malformed or out-of-bounds byte range |
| `ErrInvalidKey` | Unsafe or malformed object key or listing prefix |

Error messages must **never** include secrets, signed URLs, or raw responses from a remote server.

## Optional Interfaces

Callers discover optional capabilities by type assertion:

- **`storage.SignedURLs`** (for example, `s3`):
  - `PresignPut(ctx, key, ttl, sha256Hex, contentType) (DirectUpload, error)` — returns an upload URL and required headers enforcing the SHA-256 (lowercase hex) and content type.
  - `PresignGet(ctx, key, ttl, contentType) (string, error)` — returns a download URL asking the storage to respond with `contentType`.
- **`storage.FreeSpace`** (for example, `folder`):
  - `FreeBytes(ctx) (int64, error)` — reports bytes available on the underlying volume.

## Kind Registration and Fields

Each driver registers a `storage.Kind` in `init()` via `storage.Register`:

```go
type Field struct {
    Name          string `json:"name"`
    Label         string `json:"label"`
    Required      bool   `json:"required"`
    Secret        bool   `json:"secret"`
    ClearsSecrets bool   `json:"clearsSecrets,omitempty"`
}
```

Settings validation, secret encryption, and the Admin form are driven solely by these declarations:

- `Secret: true` — encrypted at rest and never returned by any API. A kind with any secret field (`Kind.HasSecrets() == true`) requires Hosting's master key.
- `ClearsSecrets: true` — changing this field forces secrets to be re-entered so saved credentials are never sent to a different endpoint or bucket.
- `storage.Lookup(id)`, `storage.Kinds()`, and `storage.Open(id, cfg, env)` operate on defensive copies and call `Kind.Validate(cfg)` before invoking `Open`.
- Server-wide values (such as `Env.StorageRoot`) come from Hosting's own configuration, never from per-Storage rows in `app.db`.

### Built-in Kinds

| Kind ID | Fields | Optional Interfaces | Notes |
| :-- | :-- | :-- | :-- |
| `s3` | `endpoint` (req, clearsSecrets), `region` (req), `bucket` (req, clearsSecrets), `accessKey` (req, secret), `secretKey` (req, secret) | `SignedURLs` | Bare hostname only; HTTPS always; 3xx redirects refused (304 allowed); path-style addressing |
| `folder` | `folder` (req) | `FreeSpace` | Single directory name below `Env.StorageRoot`; confined with `os.Root`; atomic `.tmp-*` writes; `<size> <md5>` sidecar beside each file; reserves segments starting with `.tmp-` or ending with `.md5`; `disk.Free` for free space |

## Adding a New Driver Kind

1. Create `internal/storage/<kind>/` implementing `storage.Driver` (and `SignedURLs` and/or `FreeSpace` if applicable).
2. Define a `storage.Kind` declaring every field (`Name`, `Label`, `Required`, `Secret`, `ClearsSecrets`) and register it in `init()` with `storage.Register`. Avoid package-level init cycles by assigning `Open` inside `init()`.
3. Validate keys/prefixes/hashes using `storage.ValidKey`, `storage.ValidPrefix`, `storage.ValidSHA256`, and `Range.Resolve`. Map all backend errors to the sentinels above without leaking secrets or raw remote bodies.
4. Keep retry and slow/doubtful-delete policies out of the driver.
5. In `internal/storage/<kind>/<kind>_test.go`, call `drivertest.Run(t, newDriver)` against an isolated instance (with a small page size so multi-page listing and early stop are exercised).
6. Add driver-specific tests for failure paths `drivertest` cannot synthesize: `ErrAccessDenied`, `ErrUnavailable`, every `CheckError` step, secret/body redaction, and any security constraints (redirects, confinement, symlinks).
7. Import the package with `_` (or directly) in Hosting wiring when ready; keep `TestCommandDependenciesStaySeparated` green (never pull Studio packages into Hosting).
8. Keep test coverage >= 80% on the new package and pass:
   ```bash
   gofmt -l .
   go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...
   ```
