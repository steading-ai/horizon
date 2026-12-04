# Backup, recovery, and export

horizon has two ways to get data out of an instance, for different jobs. The operator snapshot is the backup: it brings a database back to exactly what it was. The logical export is for reading and moving what horizon knows; it cannot be restored from. This document says what each holds and what it does not. The rules behind them are the [architecture](architecture.md) §9 and the Steading wiki's [upgrade and recovery contract](https://github.com/steading-ai/wiki/blob/main/pages/releases.md#upgrading).

## The operator snapshot

`horizon admin snapshot --file FILE --database-url URL` copies every table of the database into one file, or with `--dir DIR` into a file named for when it was taken and its schema, keeping the `--keep` newest there, in one consistent transaction, while the service goes on writing. It is the database as it stood at one moment:

- every record, area, reference, relation, contribution, decision, assessment, and placement, with every revision of each;
- every ChangeSet, its writer and client, and the changeset sequence's position;
- the external keys, the principals and their identity mappings, and the idempotency receipts, so a request retried after a restore replays as it did before;
- the instance and its ID, the compatibility floor, and goose's record of the migrations applied.

The file is a zip archive: `manifest.json`, which names the format, the horizon that took it, the schema version, the instance ID, when it was taken, and every table with its columns and rows; and one `tables/<name>.copy` per table, holding the rows in PostgreSQL's COPY text format. Generated columns, such as the search vectors, are left out and recomputed on restore. The file is written under a temporary name and renamed into place only when whole. It holds everything the database does, so keep it as private as the database itself.

`horizon admin restore --file FILE --database-url URL` rebuilds the schema with the binary's own migrations, to exactly the snapshot's version, then copies the rows back in one transaction and checks every table's rows and every resource's revision history before committing. Every ID, the instance ID, and the receipts come back as they were.

What a restore will not do:

- **Restore into a database that holds anything.** A database that already has tables, even a freshly migrated empty one, is refused. `--clean` drops everything it holds first.
- **Restore a snapshot this build cannot rebuild.** A snapshot whose schema version is not one of this build's migrations, such as one taken by a newer horizon, is refused before anything changes; restore it with a horizon whose migrations reach that version.
- **Restore a damaged snapshot.** A file whose entries do not match its manifest, or whose revisions do not run in an unbroken history, is refused before anything changes, `--clean` or not.
- **Keep later writes.** A restore brings back the database as it was when the snapshot was taken. Anything written since is gone. Stop the service before restoring, since what it writes during a restore is lost.
- **Bring back what `--clean` dropped.** The checks a file can answer run before anything is dropped, but a restore that fails while copying, because the database itself fails, leaves the database empty. Take a snapshot of a database before restoring over it with `--clean` if what it holds matters.

## The logical export

`horizon export --file FILE` writes every resource, every revision of each, and every ChangeSet, all as of one committed snapshot, as typed JSON Lines; [export-format.md](export-format.md) is its reference. It runs through the API as any client does, and it is consistent while other clients write.

It is not a backup. It leaves out the idempotency receipts, which only recovery needs, and the identity mappings, the compatibility floor, and the migration record, which belong to the deployment rather than to what horizon knows. horizon has no import from it. Use it to inspect an instance with other tools, to keep a readable record, or to carry its content somewhere else.

## Upgrades

A released migration never changes, and an upgrade from every released schema is tested with data in every table. Down migrations are a development convenience, not the way back: a snapshot taken before the upgrade is. The rpm takes it: before an upgrade that would migrate, its pre-install step has the installed release run `horizon admin snapshot --if-behind` into `/var/lib/horizon/backups`, and refuses the upgrade if that fails ([ADR-012](adrs/012-releases-follow-the-suite.md#before-an-upgrade-migrates)). To go back, reinstall the older release, stop the service, and restore the newest snapshot there with `--clean`. Where horizon is installed some other way, take the snapshot yourself before upgrading. A binary refuses to serve a schema whose compatibility floor it does not carry, and `horizon doctor --database-url URL` tells a migration that is pending, which `horizon admin migrate` applies, from a schema this build cannot serve at all, which needs a newer horizon or a restore.
