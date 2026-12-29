# Spec 039: Storages Set Up on the Admin Page

Issue: none. Design: ADR-0015. Builds on specs 005, 037 and 038. The new Admin layout for wide screens is spec 040; here the Storage screen is plain.

## Goal

Whoever installs Hosting sets up its Storages in the browser: any number, each an S3-compatible service or a folder on the server, any of them the Main Storage. No environment variable per Storage, no restart.

## Requirements

### Settings

- **FR-1** An Admin adds, changes and removes Storages on Hosting's Admin page. The settings are kept in `app.db` and take effect without a restart, also for a publish, a cleanup or a move that starts afterwards.
- **FR-2** A Storage has a name (fixed once saved, the rules of spec 037), a label that can change, a kind, an optional limit, and whether it takes audio. A Storage that does not take audio is not offered in Studio or as the destination of a move; audio that is there stays playable.
- **FR-3** Kinds: `s3` (endpoint, region, bucket, access key, secret key) and `folder` (a folder below the storage root).
- **FR-4** The first Storage becomes the Main Storage. While the Library has a Book, the Main Storage cannot be changed to another one.
- **FR-5** A Storage is saved only after a check with the settings given: it answers, a small file can be written, read back and deleted, and it does not belong to another Library. The answer says which step failed, without keys and without repeating what the other server sent. Changing only the label, the limit or "takes audio" needs no check.
- **FR-6** A Storage can be removed only when no record names it (`audioStorage`, `retired`), nothing in it is still to be freed, and no publish or move uses it. The answer says what stands in the way. Removing deletes no file in it.
- **FR-7** An existing Storage may get a new address, bucket or folder only when the place there carries this Library's id and this Storage's name, as after a copy of the files or a change of host name.

### Secrets

- **FR-8** Secret keys are encrypted in `app.db` with a master key given by whoever installs Hosting, `AUDIOBOOK_MASTER_KEY` or `AUDIOBOOK_MASTER_KEY_FILE`. The master key is not in the database, its backups, a log or an answer.
- **FR-9** Without a master key Hosting works, but a kind that has a secret cannot be saved; the page says what to do. A `folder` needs none.
- **FR-10** A saved secret is never returned. The page shows that one is set, and it can only be replaced. A new address asks for the secret again, so that a saved one cannot be sent to another server.
- **FR-11** With another master key than the one that encrypted them, Hosting starts and marks those Storages as locked. Entering the secrets again unlocks them. No Book is lost and nothing is deleted meanwhile.

### Starting

- **FR-12** Hosting starts without any Storage. A signed-in Admin is led to add the first one; a Basic Listener sees that the Library is not ready yet; publish answers 503 with a code. Sign-in stays configured by the environment.
- **FR-13** Hosting also starts when the Main Storage cannot be reached or is locked, shows this to an Admin, answers 503 for the Library, and goes on by itself when the Storage answers. It takes no Library for empty because it could not be read.
- **FR-14** When the first Storage already holds a Library (a server set up again), the page says how many Books it has and takes them over after a yes.
- **FR-15** An installation configured by the environment works unchanged after the update. With a master key set, the next start copies those settings into `app.db` once; from then on only `app.db` counts, and the Admin page lists the variables that can be deleted. Without a master key the environment goes on being used, and the page says that settings cannot be changed until there is one.

### Folder

- **FR-16** `folder` folders lie below one storage root set by the installer (`AUDIOBOOK_STORAGE_ROOT`, default `<data-dir>/storage`). An Admin gives a folder name, not a path. Symbolic links that lead out are refused, and so are two Storages in the same or nested folders.
- **FR-17** Hosting itself takes uploads for a `folder` and streams its audio, with Range. Listener access, size and hash checks are the same as for S3.
- **FR-18** The free space of the disk is known: it is shown and checked before a publish or a move, beside the optional limit.
- **FR-19** A `folder` can be Main or Audio Storage beside `s3`, and Move Audio works between all kinds.
- **FR-20** The Library of an installation with `AUDIOBOOK_STORAGE=fs` is carried over to the new layout at the first start, without needing the space twice, and goes on after an interruption. The old files stay until the new layout is complete.

### One driver API

- **FR-21** Library, publish, cleanup and Move Audio reach every kind through one internal driver API. A shared set of tests states what a driver must do; every kind passes it.
- **FR-22** `docs/storage-drivers.md` describes the API for whoever adds a kind to the code. Loading drivers from outside the binary is not part of this spec.

### Clients

- **FR-23** Studio of spec 037 works without a change, with every kind.

## Not in this spec

Changing the Main Storage of a Library with Books; plugins loaded at run time; WebDAV, SFTP and drive services; changing the master key without entering the secrets again; the desktop layout (spec 040).

## Acceptance

1. A new installation with sign-in and a master key only: an Admin adds a folder as Main Storage and an S3 service for audio, and Studio publishes a Book to them.
2. An installation configured by the environment is updated, gets a master key, restarts, and serves the same Books after the variables are deleted.
3. An `fs` installation is updated and stopped in the middle of the change of layout; after the next start all Books play.
4. A copy of `app.db` without the master key gives away no secret.
5. A Book is moved from S3 to a folder and back while it plays.
6. The Main Storage is off when Hosting starts; it is switched on, and the Library appears without a restart.
