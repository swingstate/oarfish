# ADR 0026: Board profiles can be installed apart from releases

- Status: **Accepted** (the signing key is the proposal of the implementation, open for the owner)
- Date: 2026-12-26

## Context

Board profiles were embedded in the program only (ADR 0007, decision 3). The owner wants to add and update them without a release, and only signed ones (no own unsigned profiles).

## Decision

1. One file, `release/boards/boards.json`: `schema_version`, `list_number` and the board and SoC profiles. It is data only. A profile can name only handlers that are compiled into the program.
2. The owner signs the line `board-list <number> <sha256>` with the key of the scope `apps`, the key of the app list (ADR 0023). The first word keeps one signature from passing as the other. A new key would need a new key list for no gain: board profiles are read by the unprivileged service only.
3. The service downloads the list from the default branch when a person asks, or takes the two files by upload. It verifies them itself, keeps them in `boards/` of its state folder and verifies them again at every start. A lower number is refused, the same number must be the same bytes. No root operation and no component set change.
4. The built-in profiles stay. A listed profile replaces a built-in one only with a higher `version`; the generic profile cannot be replaced.
5. A profile the program does not understand is left out and counted, so that one new board does not stop the others.

## Consequences

- A new board that needs no new handler works after installing a list. A new function still needs an Oarfish release.
- A compromised service could ignore the check; it is already able to say what it wants about the hardware, and no privileged step reads these files.
- A new list: change the file, raise `list_number`, run `scripts/sign-board-list.sh KEY_FILE`, commit the signature.

## Amendment A1: no control on the page Hardware (2026-12-28, D-C176)

Board profiles come with the releases for now, and a finished profile hardly changes. The page Hardware therefore no longer shows the number of the list and no longer offers the download and the upload (decision 3 stays as the behaviour of the service). The routes `POST /api/v1/boards/check` and `/upload`, the signature check and an installed list keep working. The control can come back when a list is published between releases.
