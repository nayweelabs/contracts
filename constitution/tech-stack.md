# Tech Stack

## Stack

- **CT-STACK-1** 2026-11-11 · Schemas are JSON Schema, draft 2020-12.
- **CT-STACK-2** 2026-11-11 · The tests are Go. They check every sample against its schema, and every schema against the draft.

## Layout

```
envelope/v1/        the envelope every answer shares
error/v1/           the one error format
event/v1/           the event envelope every event shares (CloudEvents)
apiversion/v1/      every apiVersion form, the old forms it replaces and its kinds (one table for every app)
<app>/<version>/    one app's contract: <kind>.schema.json, samples/<kind>.json and events.asyncapi.yaml
<app>/config/<version>/  one app's settings file (config.yaml): config.schema.json and samples/config.json, changed in place as CT-RULE-1 says
```

## Rules

- **CT-RULE-1** 2026-11-11 · changed 2027-01-02 · A contract version's name says its stage, and a finished version only grows, as the list below says.
  - `v3alpha1` is a draft and may break; a break takes the next number (`v3alpha2`).
  - The next alpha gets its own schema files beside the old one; the old alpha may be dropped at once, with no four steps and no upgrade step.
  - `v3beta1` rarely breaks; a break takes the next number (`v3beta2`) and is said in the release note and in the contract's description.
  - A beta may be dropped without the four steps, like an alpha.
  - `v3` is finished and never breaks.
  - A break of a finished version is a new version beside it, starting as an alpha: `v4alpha1` beside `v3`.
  - Every version made before 2027-01-02 is finished, including one that exists only on an epic branch.
  - A version name is not a release tag (V-4, V-8).
  - **patch** (`fix:`), in place, at any time: a description, a typo or a sample.
  - **minor** (`feat:`), in place: a new optional field with its marker (CT-RULE-7), a new schema file, a new message in the folder's catalog, a new word in an open word field (a field with a pattern, not a fixed list, such as a `code`), or a new value in a fixed list.
  - **minor** (`feat:`), in place: a pattern widened to accept more values.
  - **minor** (`feat:`), in place: a changed default, its old value kept in `x-nw-default-history` (CT-RULE-7).
  - **minor** (`feat:`), in place: a field marked `deprecated` with `x-nw-replaced: { by }`.
  - **new version beside it**, with its own schema files, for everything else: removing or renaming a field, changing its type, narrowing its values, adding a required field, or pointing a `$ref` at another contract version.
  - A new version moves as CT-RULE-8 says, with an upgrade step only where CT-RULE-3 asks for one.
  - Each field a new version no longer has keeps an `x-nw-removed: { by, in }` note.
  - A new version adds schema files, so it is a `feat:` pull request and a minor release of the contracts package.
  - Its title names it: `feat(designer-config): new version v2alpha1`.
  - The owner's approval of that pull request, or of the epic it merges into (V-13), is the yes to it.
  - `feat!:` is only for a break of the contracts package itself (V-3).
  - A listed word keeps its meaning and is never reused.
  - A finished version is removed only at CT-RULE-8's tidy step.
- **CT-RULE-2** 2026-11-11 · Every schema has at least one sample. The app's own tests check that its real answer matches each sample, so a sample can be written before the app gives that answer.
- **CT-RULE-3** 2026-11-11 · changed 2027-01-02 · A new version of **stored data** comes with its upgrade step from the finished version before it, tested with samples of both versions.
  - Stored data is what is written and read again later: designs, config files, saved records, the event history a server keeps, and a rule's run log.
  - Data in an alpha needs no step.
  - An answer needs no step: its reader asks for the version it reads, and the writer answers every version a reader still pins (CT-RULE-8).
  - A live event needs no step: it comes in the version the server answers in.
  - The steps for answers that exist already stay, until the readers that mix versions (control-room, servers) read one version.
  - No new step for an answer is made.
- **CT-RULE-4** 2026-11-11 · changed 2027-01-02 · An app writes no fields beyond those its shapes list; three shapes stay open:
  - a design's `spec`, written by its user;
  - the `spec` of a record that two app versions share at once (ADR-S15);
  - a kanban card, which people write by hand and other tools write too, so kanban keeps every field it does not know and writes it back unchanged.
  - What a reader does with fields it does not know: G-CODE-10.
- **CT-RULE-5** 2026-11-12 · Every field in a schema has a description that says what it is and why it exists. The schema is where a field's meaning is written down; code, READMEs and designs point to it instead of repeating it.
- **CT-RULE-6** 2026-12-23 · changed 2027-01-02 · A field that names the things acting on this one is `<verb>edBy`, such as `visitedBy`, `touchedBy` and `linkedBy`. A field that names a place something comes from or goes to is `<verb>From` or `<verb>To`, such as `capturedFrom`, `suggestFrom` and `exportTo`. It holds for new fields; a field in a finished contract version keeps its name (CT-RULE-1).
- **CT-RULE-7** 2026-12-26 · changed 2027-01-02 · Each optional field has exactly one of three markers, which says what a reader uses when the field is missing (G-CODE-9). A required field has none.
  - `default`, JSON Schema's own keyword: a fixed value.
  - `x-nw-missing: none`: a missing field means none, which by the field's type is no value, an empty list or an empty map. An empty value is always written this way, never as a `default`.
  - `x-nw-default: <rule-name>`: the value is worked out by a rule written once in contracts' shared reader; the name must name a rule that exists there.
  - A shape it points to in another folder gets its markers in that folder.
  - A changed default keeps its old values in `x-nw-default-history`, each `{ version, value }`: the latest contracts release when the pull request was written, and the old default. It keeps at most 3.
  - Contract versions written before this rule may still carry the old names (`x-missing`, `x-default`) or no marker. A file gets the `x-nw-` names the next time it changes, never in a mass rewrite; until then the shared reader reads both names.
  - How a marker may change: CT-RULE-1.
- **CT-RULE-8** 2027-01-02 · A contract moves from one version to the next only in four steps, each green on its own (each pull request moves one pin), usually in this order: contracts first, then its readers, then the writer.
  - **Add**: contracts adds the new version beside the old one. Every contracts release only adds to its finished versions, so a pin moved alone stays green.
  - **Readers read both**: each reader moves its contracts pin, then reads the old version and the new one.
  - **Writer switches**: the writer moves its pin, then writes the new version.
  - **Tidy**: readers stop reading a version once it is older than the finished version before the newest. Once no reader's pin still asks for it, the writer stops answering it. If no code on `main` or an epic branch uses it any more and no release ever did, contracts removes its schemas; otherwise it stays, since a stored file may still carry it.
  - For answers and live events, a reader reads the newest finished version and the one before it.
  - A stored file in any finished version is still upgraded to the newest, step by step (CT-RULE-3).
  - The versions made before 2027-01-02 that are older than those two go at Tidy steps; the commit type of each drop: V-15.
