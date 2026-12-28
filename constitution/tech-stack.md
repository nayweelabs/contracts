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
```

## Rules

- **CT-RULE-1** 2026-11-11 · changed 2026-12-28 · Once an app has released a version, what that version's schemas say never changes. Changing or removing anything is a new version. Only adding is allowed, in two places: a new schema file in the version, and a new word in the description of an open word field (a field with a pattern, not a fixed list, such as a `code`). A listed word keeps its meaning and is never reused. A version is released once a tagged release of an app (for example a Designer release) reads or writes it. Until then contracts may still change it, and each change is a pull request the owner approves.
- **CT-RULE-2** 2026-11-11 · Every schema has at least one sample. The app's own tests check that its real answer matches each sample, so a sample can be written before the app gives that answer.
- **CT-RULE-3** 2026-11-11 · A new version comes with its upgrade step from the one before, tested with samples of both versions.
- **CT-RULE-4** 2026-11-11 · changed 2026-12-26 · An app's own shapes allow no fields beyond those listed. Three shapes stay open: a design's `spec`, written by its user; the `spec` of a record that two app versions share at once (ADR-S15), so an older reader accepts fields a newer app adds; and a kanban card, which people write by hand and other tools write too, so kanban keeps every field it does not know and writes it back unchanged.
- **CT-RULE-5** 2026-11-12 · Every field in a schema has a description that says what it is and why it exists. The schema is where a field's meaning is written down; code, READMEs and designs point to it instead of repeating it.
- **CT-RULE-6** 2026-12-23 · A field that names the things acting on this one is `<verb>edBy`, such as `visitedBy`, `touchedBy` and `linkedBy`. A field that names a place something comes from or goes to is `<verb>From` or `<verb>To`, such as `capturedFrom`, `suggestFrom` and `exportTo`. It holds for new fields; a released field keeps its name (CT-RULE-1).
- **CT-RULE-7** 2026-12-26 · A schema version first written after this rule says, with one of three markers on each optional field, what a reader uses when that field is missing (G-CODE-9):
  - `default`, JSON Schema's own keyword: a fixed value, which a reader uses when the field is missing.
  - `x-missing: none`: a missing field means none, which by the field's type is no value, an empty list or an empty map.
  - `x-default: <rule-name>`: the value is worked out by a rule written once in contracts' shared reader; the name must name a rule that exists there.
  - In such a version, every optional field written in the version's own files has exactly one of the three, and a required field has none. A shape it points to in another folder's released version gets its markers in that folder's own new version.
  - An empty value (no value, an empty list, an empty map) is written as `x-missing: none`, never as a `default`.
  - A product's versions written before this rule get no markers, as a released version never changes (CT-RULE-1). Their defaults are written once, in the upgrade step to the product's first version with markers (CT-RULE-3).
  - Once a version is released, changing a marker or its value is a new version (CT-RULE-1, G-CODE-9).
