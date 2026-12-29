# ADR-0015: Storages Are Set Up on the Admin Page and Kept in the Database

- **Status:** Accepted
- **Date:** 2026-12-29
- **Amends:** ADR-0005 and ADR-0014 (configuration by environment, `fs` alone), Constitution V

## Context

Hosting is installed by different people in different ways. Each **Storage** needs five or six environment variables and a restart, the **Main Storage** is configured unlike the others, and a folder on the server cannot be combined with object storage. ADR-0014 rejected settings on the Admin page because credentials came only from the environment.

## Decision

- **Storages** are added, changed and removed by an **Admin** on Hosting and kept in `app.db`. All are configured alike, any number, each of a kind: S3-compatible, or a folder on the server.
- Their secrets are encrypted there with a master key that comes from the environment or a file, never from the database. Secrets for sign-in, sessions and Pairing stay in the environment.
- Hosting starts without a **Storage** and without a reachable one, so that an **Admin** can repair the settings in the browser.
- Existing environment settings are taken over once; after that only the database counts.
- An **Admin** chooses folder names below one root that the installer sets, not paths.
- All kinds sit behind one driver API inside the binary, with one set of tests. The **Library** has one layout for all kinds, content-addressed as in ADR-0005.

Alternatives rejected:

- **A key made by Hosting and kept beside the database:** easier to install, but every backup would hold both.
- **Environment and database side by side:** nobody could tell which one counts.
- **Drivers loaded from outside now:** they would hold credentials and run on the server; the API has to prove itself with two kinds first. Services without S3 can often be put behind a gateway that speaks it.
- **Keeping the `fs` layout as a second Library:** every feature of ADR-0014 would have to be written twice.

## Consequences

- An **Admin** account now decides where files and credentials go. It cannot read a saved secret or send it to a new address.
- Losing the master key means entering the secrets again; losing `app.db` means setting up the **Storages** again. The **Books** are in the **Storages** and are found there.
- Audio in a folder on the server passes through Hosting and uses its bandwidth.
- An `fs` **Library** changes its layout once; an older version cannot read it afterwards.
