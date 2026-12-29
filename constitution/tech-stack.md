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
<app>/config/<version>/  one app's settings file (config.yaml): config.schema.json and samples/config.json, changed in place within the major
```

## Rules

- **CT-RULE-1** 2026-11-11 · changed 2026-12-29 · A schema's major version (its folder) changes only as the list below says, once a tagged release of an app (for example a Designer release) reads or writes it. Until then it may change in any way, each change a pull request the owner approves.
  - **patch** (`fix:`), in place: a description, a typo or a sample.
  - **minor** (`feat:`), in place: a new optional field with its marker (CT-RULE-7), a new schema file, a new message in the folder's catalog, a new word in an open word field (a field with a pattern, not a fixed list, such as a `code`), or a new value in a fixed list.
  - **minor** (`feat:`), in place: a changed default, its old value kept in `x-nw-default-history` (CT-RULE-7).
  - **minor** (`feat:`), in place: a field marked `deprecated` with `x-nw-replaced: { by }`.
  - **new major version**: a new folder next to the old one, for removing or renaming a field, changing its type, narrowing its values, or adding a required field. It comes with its upgrade step (CT-RULE-3). Each field it no longer has keeps an `x-nw-removed: { by, in }` note.
  - A new major version adds a folder, so it is a `feat:` pull request and a minor release of the contracts package. Its title names it (`feat(designer-config): new major version v2`), and the owner's approval of that pull request is the yes to it. `feat!:` is only for a break of the contracts package itself (V-3).
  - A listed word keeps its meaning and is never reused. A major version's folder is never removed.
- **CT-RULE-2** 2026-11-11 · Every schema has at least one sample. The app's own tests check that its real answer matches each sample, so a sample can be written before the app gives that answer.
- **CT-RULE-3** 2026-11-11 · changed 2026-12-29 · A **new major version** comes with its upgrade step from the one before, tested with samples of both versions.
- **CT-RULE-4** 2026-11-11 · changed 2026-12-26 · An app's own shapes allow no fields beyond those listed. Three shapes stay open: a design's `spec`, written by its user; the `spec` of a record that two app versions share at once (ADR-S15), so an older reader accepts fields a newer app adds; and a kanban card, which people write by hand and other tools write too, so kanban keeps every field it does not know and writes it back unchanged.
- **CT-RULE-5** 2026-11-12 · Every field in a schema has a description that says what it is and why it exists. The schema is where a field's meaning is written down; code, READMEs and designs point to it instead of repeating it.
- **CT-RULE-6** 2026-12-23 · A field that names the things acting on this one is `<verb>edBy`, such as `visitedBy`, `touchedBy` and `linkedBy`. A field that names a place something comes from or goes to is `<verb>From` or `<verb>To`, such as `capturedFrom`, `suggestFrom` and `exportTo`. It holds for new fields; a released field keeps its name (CT-RULE-1).
- **CT-RULE-7** 2026-12-26 · changed 2026-12-29 · Each optional field has exactly one of three markers, which says what a reader uses when the field is missing (G-CODE-9). A required field has none.
  - `default`, JSON Schema's own keyword: a fixed value.
  - `x-nw-missing: none`: a missing field means none, which by the field's type is no value, an empty list or an empty map. An empty value is always written this way, never as a `default`.
  - `x-nw-default: <rule-name>`: the value is worked out by a rule written once in contracts' shared reader; the name must name a rule that exists there.
  - A shape it points to in another folder gets its markers in that folder.
  - A changed default keeps its old values in `x-nw-default-history`, each `{ version, value }`: the latest contracts release when the pull request was written, and the old default. It keeps at most 3.
  - Major versions written before this rule keep their markers (`x-missing`, `x-default`, or none), and the shared reader reads both names.
  - How a marker may change: CT-RULE-1.
