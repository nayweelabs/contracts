# contracts

What every app of the org answers, written down once. Each answer has a schema and a sample. An app and its readers test against the same files, so a change that breaks a reader is caught early.

The rules and the layout of the folders are in `constitution/tech-stack.md`; the purpose and the words are in `constitution/mission.md`.

## What is here

- `envelope/v1/`, `error/v1/`, `event/v1/`: the shapes every answer, error and event shares.
- `event/v2/`: event/v1 with who caused the event, `actor` and `actorsource` (env, git or os), as two flat CloudEvents extension attributes (G-STACK-20); `UpgradeEvent` is the step from v1. mankit/v5's `stream.gapped` is the gapped event on it. `actorsource` `header` is the NW-Actor header of a signed-in request. mankit/v5's `store-changes` (`.changes.json`, form `naywee/mankit/changes/v1`) is who made the last 32 changes in a turn, with the digest of what each left at each key, which a server matches to name who made a change it did not make itself.
- `envelope/v2/`: the envelope with `source` for where an answer comes from and each error a Problem (`problem/v1`). An app moves to it with its next contract version; envelope/v1 stays until each app moves, and `version/v1` stays on envelope/v1 for good.
- `envelope/v3/`: envelope/v2 with each error a problem/v2 (its schema; forms row naywee/contracts/problem/v2).
- `problem/v2/`, `question/v2/`, `version/v2/`: the shared shapes for a contract on envelope/v3 (each schema; their forms rows).
- `problem/v1/`: the one Problem shape every app reports what went wrong in (ADR-S21), for errors and for problems an answer worked around. `error/v1` stays until each app moves.
- `version/v1/`: the one version answer every app serves in every contract version (ADR-S03): the contract versions it serves, in `supportedContracts`. designer/v1's Version stays until each app moves.
- `mankit/v1/`: what mankit serve answers for every app: the record a detached `serve` writes, the `servers` answers, the `<product>.stream.gapped` event a client of `GET /api/events` gets when it missed events, the change queue's ticket, backend marker, the `<app> queue` answer and the `<app> config queue` answer (`QueueSettings`), the store's journal (`StoreJournal` and `StoreJournalChange`, JSON lines; how its lines follow each other and how long it lives is in `store-journal.schema.json`) and its unfinished-change mark (`StoreUnfinished`), the `<app> store unfinished list` and `clear` answers (`StoreUnfinishedList`, `StoreUnfinishedCleared`), the `<app> license show` answer (`LicenseShow`: the license state, the build, the licenses taken and refused, and each feature's state and where it is unlocked from), the signed license file (`license-file.schema.json`, its payload in `license-payload.schema.json`), the `<app> help -o json` answer (`Help`: the commands and flags the H-1 layout shows, and the old forms of renamed commands), and in `defs.schema.json` the shapes mankit gives every app's answers, such as a feature switch's state, which each app's own feature list references, a store key (`storeKey`) and a change cut short (`storeUnfinishedChange`). Each app lists that event in its own `events.asyncapi.yaml`.
- `mankit/v2/`: the answers of mankit's own commands in `mankit/v1/`, on envelope/v2, for an app whose contract is on envelope/v2 (designer/app/v2 first); an app on envelope/v1 answers by `mankit/v1/`. Each takes its kind and data from `mankit/v1/` (`$defs/data`), where they are written. `UpgradeMankit` is the step from v1.
- `mankit/v3/`: the license format v2 (apiVersion `elderlygate/mankit/license/v2`, ADR-L8, L10) and the trial as a rule in mankit (ADR-L9): the signed license file (`license-file.schema.json`), its payload (`license-payload.schema.json`: its one kind (ADR-L8), the product `lines` a license opens and the feature id form of G-STACK-17), the trial note an app writes in its own folder (`trial-started.schema.json`), and the answers on them, each on envelope/v2: `<app> license list` (`LicenseList`: every license with its id and place and the one active marked, and every refused file with why; the one home of a license's fields), `<app> license show` (`LicenseShow`: the state `free`, `trial` or `licensed` and `warn`, worked out once, the active license in license list's row, the trial on its own and the features) and `<app> license show <id>` (`License`: one license, in that same row). Beside them, `<app> feature list` (`FeatureList`: every feature of the app, each row mankit/v1 defs' feature state), which `<app> feature enable` and `disable` answer too, as they print the list again. The config door of every app (ADR-S04): `GET /api/config` answers `ConfigFile` (the app's config.yaml as text, each secret hidden, and its version), which `PUT /api/config` answers too; the PUT's body is `config-file-put.schema.json`, the text and the version it was read at. `GET /api/commands` answers `CommandList` (`commands.schema.json`): the app's command and every command the server serves over HTTP, each with `cliOnly`, true when the machine set `NW_{PRODUCT}_{COMMAND}_CLI_ONLY=true` (ADR-S04), so a page shows a CLI-only one before it is clicked. The trial note's apiVersion, `elderlygate/mankit/trial/v1`, is its own form, whatever folder it sits in. `UpgradeLicenseShow` is the step from mankit/v2's LicenseShow; what happens to a license file of an older form is its row's in `apiversion/v2/forms.yaml`. mankit's other answers stay as `mankit/v2/` gives them.
- `mankit/v4/`: mankit's naywee file forms and its answers on envelope/v3 (each schema; forms rows naywee/mankit/*/v2, and the license file naywee/mankit/license/v3, now an old form on the license/v4 row), and `app-config.schema.json`: the part of every app's config.yaml all apps share, mankit/v3's with an empty (null) spec or key read as left out.
- `mankit/v5/`: the license file naywee/mankit/license/v4, a tier per product (`license-file.schema.json`, its payload in `license-payload.schema.json`; its forms row); and the answers that carry a feature's tier, now free, pro or enterprise: `<app> feature list` (`FeatureList`) and `<app> license show` (`LicenseShow`), each on mankit/v5 defs' feature state (`defs.schema.json`); and the license row that names a tier per product: `<app> license list` (`LicenseList`), `<app> license show <id>` (`License`) and license show's active license; `<app> config list` (`ConfigList`), each row naming where its value came from, an environment variable among them (G-STACK-19), and leaving a secret's value out as the diagnostics report does (`redacted`). `UpgradeLicensePayload` moves a license/v3 payload; `UpgradeMankitV5` moves mankit/v4's FeatureList, LicenseShow, LicenseList, License and ConfigList. The report `--diagnose` writes, naywee/mankit/diagnostics/v1 (`DiagnosticsReport`, `diagnostics-report.schema.json`; its forms row), a document of its own with no answer envelope. mankit's other answers stay as `mankit/v4/` gives them.
- `<app>/<version>/`: one app's contract, named by its product ID. `designer/v1/` is the first.
- `designer/v3/`: designer's answers for the Designer UI (forms row naywee/designer/app/v3): designer/v2 with style labels, icons by name, Properties' tabs and the styles step of project migrate, and `IconList` and `ProjectFacts` (each schema), a line label's place in layout.yml and the tidy move `label`, without the board's finding rail setting. `UpgradeDesignerV3` is the step from v2. A design's own files have whole-file schemas too: `layout-file`, `design-file` (design.yml) and `definitions-file` (definitions.yml).
- `designer/v4/`: designer's answers (forms row naywee/designer/app/v4; `UpgradeDesignerV4` is the step from v3), the design files in their form naywee/designer/design/v4 (`design-file`, `definitions-file`; `layout-file` stays layout/v2; what a style and a colour name may say is in `defs.schema.json`; `nw-designer project migrate` moves a design from v3), and Designer's config.yaml (`app-config.schema.json`, forms row naywee/designer/config/v1, no step), with the optional `projects_home`, the folder new projects go in.
- `control-room/v1/`: control-room's answers, on envelope/v2: the snapshot (`Snapshot`), its settings (`SettingList`), the outlaws (`OutlawList`) and the work list (`WorkList`), with the shapes they share in `defs.schema.json`. Its other kinds are in the envelope only for now (forms.yaml).
- `hubman/v1/`: hubman's answers, on envelope/v2: `product list` (`ProductList`), `product show` (`Product`), `product path` (`ProductPath`, which control-room and every CLAUDE.md read), `product check` (`ProductCheck`), `product install`, `update`, `uninstall` and `self-update` (`ProductChanges`), `release list` (`ReleaseList`), `token show` (`TokenShow`, never the token) and `doctor` (`Doctor`), with the shapes they share in `defs.schema.json`; and its files as Resources: catalog.yaml (`Catalog`) and installed.json (`Installed`, whose spec, product records and every shape in them stay open, as two hubman versions read it at once, CT-RULE-4). config.yaml waits until mankit reads a config in Resource form. Its version answer is `version/v1` and its help mankit/v2's `Help`.
- `hubman/v2/`: hubman's answers for hubman v2, on envelope/v3 with problem/v2: every kind of `hubman/v1/`, with a problem it worked around in its data and `errors` only for a failed run (`Error`), `release notes` (`ReleaseNotes`: each release with its notes as GitHub gives them, its date, page and folded headings, newest first) and `product migrate` (`ProductMigrate`: one app's files in one folder moved one form up by the app's own migrate command, ADR-S16, what became of each file and the app's own answer), with the shapes they share in `defs.schema.json`; and config.yaml as a Resource (`Config`, form `naywee/hubman/config/v1`), written to mankit v5's agreed shape for every app's config; on mankit/v3 app-config, with hubman's own keys beside mankit's. Its feature list is mankit/v4's `FeatureList` and its config, location and confirm answers mankit/v4's, never copied; its version answer is `version/v2`, its help mankit/v4's `Help` and a change waiting for a yes `question/v2`; catalog.yaml in the form `naywee/hubman/catalog/v2` (`Catalog`, with `supported_from`), the mark `not_supported` in the product answers and doctor, and `UpgradeHubmanCatalog`, the step from catalog/v1. installed.json keeps its `hubman/v1/` form. `UpgradeHubman` is the step from v1: the envelope to v3, every Problem to problem/v2, then the app's form.
- `gitman/v1/`: gitman's answers from gitman v3, on envelope/v3 with problem/v2, the shapes they share in `defs.schema.json`, and config.yaml as a Resource (`app-config.schema.json`, form `naywee/gitman/config/v1`), and its live events in `events.asyncapi.yaml`. Its kinds and what it takes from mankit are its rows in `apiversion/v2/forms.yaml`.
- `licenser/v1/`: nw-licenser's answers, on envelope/v1: `nw-licenser key list` (`KeyList`) and `nw-licenser license create` (`LicenseCreate`, whose license fields are mankit/v1's license payload).
- `licenser/v2/`: nw-licenser's answers on envelope/v2, for the license format v2: `KeyList`, its keys licenser/v1's, and `LicenseCreate`, whose license fields are mankit/v3's license payload. `UpgradeLicenser` is the step from v1; a trial or release-trial has no v2 form and is refused.
- `licenser/v3/`: nw-licenser's answers on envelope/v3, naywee/licenser/app/v3, for the license file naywee/mankit/license/v3 (each schema), and its config.yaml, naywee/licenser/config/v1 (`app-config.schema.json`). `UpgradeLicenserV3` is the step from v2; `UpgradeLicenseFile` moves a license/v2 file.
- `licenser/v4/`: nw-licenser's answers on envelope/v3, naywee/licenser/app/v4, for the license file naywee/mankit/license/v4 (each schema): `KeyList`, and `LicenseCreate`, whose license fields are mankit/v5's license payload; its config.yaml stays `licenser/v3/`'s. `UpgradeLicenserV4` is the step from v3.
- `upgrade.go`: the steps that upgrade an answer from one version to the next (CT-RULE-3), one Go function `Upgrade<Kind>` per step, such as `UpgradeEnvelope` from envelope/v1 to envelope/v2. Each is tested by pairs in `testdata/upgrade/<dir>/<from>-<to>/`. Go only for now, as the readers that mix versions are Go.
- `apiversion/v2/`: the one live table of every apiVersion form; what a row means is its schema, `forms.schema.json`.
- `apiversion/v1/`: the table as released in v2.7.0, kept and never updated.

An answer has five fields: `apiVersion`, `kind`, `ran`, `data` and `errors`. `ran` says where it came from: the name, the app, its version and the contract version. A reader asks for a version with `--contract v1` or the `Accept-Contract: v1` header. An app that cannot answer it gives the error `unsupported_contract` and lists the versions it supports. In envelope/v2, `ran` is `source`, and that error is a Problem of type `unsupported_contract`; the app's version answer lists the versions it serves.

An event is a CloudEvents 1.0 event. An app lists its events in `events.asyncapi.yaml` (AsyncAPI 3.0), and each event has a schema and a sample.

## The change queue on disk

Every app that changes a served thing shares one queue in `<served folder>/<app folder>/.queue/` (ADR-S14), and two app versions may share it at once. So within `mankit/v1` these rules never change; a change to them is a new version.

- The folder and its `bad/` are mode 0700. It holds `lock`, `turn`, `turn.lock`, `bad/`, `backend`, `.gitignore` (holding `*`), the tickets, `<id>.json` (`queue-ticket.schema.json`), and beside each ticket its lock file, `<id>.lock`. Names starting with a dot are not tickets and are left alone. Among them may be mankit store's marks of an unfinished change, `.unfinished-<id>.json` (`store-unfinished.schema.json`). Among them too is `.changes.json`, who made the last changes in the turn (mankit/v5 `store-changes.schema.json`). A lock file is never moved to `bad/`: one without its ticket is removed once no process holds it. `lock` and `turn.lock` are never removed. Anything else that is not a readable ticket is moved to `bad/`, never over a file already there, and said.
- A ticket and the `backend` marker both carry apiVersion `elderlygate/mankit/queue/v1`, told apart by kind: `QueueTicket` and `QueueBackend`.
- `backend`, when present, names the backend every writer of the folder takes turns with (`queue-backend.schema.json`): `files` is the rest of this section; without it the backend is `files`. It never holds an address or a token, and it is changed only while holding `lock` with the line empty. A backend that is unknown, cannot be read or cannot be reached is refused with `queue_backend_unsupported`; an app never falls back to files.
- A lock is an exclusive lock on a whole lock file (`flock` on Linux and macOS, `LockFileEx` on Windows), only ever tried without waiting. Only `lock`, `turn.lock` and `<id>.lock` are locked; a file others read (`turn`, a ticket) is never locked, since a lock on Windows keeps others from reading what it covers.
- `lock` is held while a ticket is written, the folder is read, or a ticket is removed. A process locks `<id>.lock` and then writes its ticket whole (through a temporary dot-file renamed into place), both before `lock` is given up.
- `<id>.lock` is opened and removed only while holding `lock`, but for one case: a process that cannot get `lock` while leaving removes its own ticket and `<id>.lock` without it, since ids are never reused. A process holds its ticket's `<id>.lock` from before writing the ticket to after removing it. A reader that can take that lock knows the process has ended and removes the ticket and its lock file.
- A process takes the turn, by locking `turn.lock`, only while it holds `lock` and its ticket is first, and holds it until its change is written and read back. While it holds it, `turn` holds its ticket's id and the time it took the turn (RFC 3339), one per line, written whole; it removes `turn` before giving the turn up.
- A process limits its own change: past its limit (2 minutes unless its app sets `queue.limit`) its write is told to stop; a write that then stops with an error fails with `change_too_long`, and the turn is given up once the write has returned. A write that returned no error is always read back and reported as done or `not_read_back`, never `change_too_long`. Others never judge how long a holder runs. How long a process waits for its turn (`queue.wait`, 30 seconds unless set) bounds only its own waiting. So apps sharing a queue may set both apart.
- A ticket is touched every 5 seconds while it waits and runs. A ticket whose lock is held but which was not touched for 30 seconds is stale and moved to `bad/`. These two never change, as every app reads every other's tickets by them.
- A ticket's id is 20 digits, after every id in the line; the lowest goes first.

## Use from Go

The package `go.naywee.com/contracts/v2` embeds every schema, sample and table, so an app's tests check its real answers here, without a copy:

```
go get go.naywee.com/contracts/v2
```

```go
import "go.naywee.com/contracts/v2"

err := contracts.Validate("envelope/v2/envelope.schema.json", body)
```

`contracts.FS` holds the files themselves. `contracts.Closure(path)` gives a schema and every schema it reaches by `$ref`, for mankit/v4's `FileSchema` and `DocumentSchema`.

## Test

```
go test ./...
```

The tests check that:

- every schema is valid against draft 2020-12;
- every sample meets its schema, and every schema has a sample;
- every event in an `events.asyncapi.yaml` is a valid event, with its schema and sample;
- every file in `testdata/bad/<dir>/<version>/<kind>/` is refused by its schema;
- every license file in `testdata/good/` and the sample meets the rules its schema cannot read from the signed payload, and each in `testdata/bad/mankit/<version>/license-file/payload/` breaks one of them (the schema's descriptions say which);
- the `signature` of every license file in `testdata/` and the samples is a placeholder: it names key id `test-2026` but no key signed it, and nothing here checks it (mankit's tests sign with a throwaway key made per run), so reuse a file's shape, never its signature;
- every file in `testdata/good/` meets its schema: the shapes a schema takes beyond its one sample;
- every upgrade pair in `testdata/upgrade/<dir>/<from>-<to>/` (`<case>.<from>.json` and `<case>.<to>.json`) is a sample of the older version and the sample of the newer one its upgrade step makes, no file is without its partner, and every `<case>.refused.json` is refused by the step;
- the apiVersion table lists each form once, and each old form in one row only; a row with old forms has its upgrade command;
- the closure of every schema holds every schema its `$ref`s name.

## License

Elastic License 2.0 (ELv2), see [LICENSE](LICENSE).
You may use, copy and change this code. You may not offer it as a hosted or managed service,
and you may not remove or get around its license keys.

Versions released before this license was added carried no license: all rights reserved.
