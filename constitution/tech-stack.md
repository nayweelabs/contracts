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

- **CT-RULE-1** 2026-11-11 · changed 2026-12-08 · Once an app has released a version, what that version's schemas say never changes. Changing or removing anything is a new version. Only adding is allowed, in two places: a new schema file in the version, and a new word in the description of an open word field (a field with a pattern, not a fixed list, such as a `code`). A listed word keeps its meaning and is never reused.
- **CT-RULE-2** 2026-11-11 · Every schema has at least one sample. The app's own tests check that its real answer matches each sample, so a sample can be written before the app gives that answer.
- **CT-RULE-3** 2026-11-11 · A new version comes with its upgrade step from the one before, tested with samples of both versions.
- **CT-RULE-4** 2026-11-11 · An app's own shapes allow no fields beyond those listed. Two shapes stay open: a design's `spec`, written by its user, and the `spec` of a record that two app versions share at once (ADR-S15), so an older reader accepts fields a newer app adds.
- **CT-RULE-5** 2026-11-12 · Every field in a schema has a description that says what it is and why it exists. The schema is where a field's meaning is written down; code, READMEs and designs point to it instead of repeating it.
- **CT-RULE-6** 2026-12-23 · A field that names the things acting on this one is `<verb>edBy`, such as `visitedBy`, `touchedBy` and `linkedBy`. A field that names a place something comes from or goes to is `<verb>From` or `<verb>To`, such as `capturedFrom`, `suggestFrom` and `exportTo`. It holds for new fields; a released field keeps its name (CT-RULE-1).
- **CT-RULE-7** 2026-12-25 · A schema says what a reader uses when an optional field is missing (G-CODE-9), with one of three markers on that field:
  - `default`, JSON Schema's own keyword: a fixed value, which a reader uses when the field is missing.
  - `x-missing: none`: a missing field means none: no value, an empty list or an empty map, by the field's type.
  - `x-default: <rule-name>`: the value is worked out by a rule. The name is a rule written once in contracts, and a name that is not one is wrong.
  - In a new schema version, every optional field has exactly one of the three, and a required field has none.
  - Markers are used only in new versions. A released version never changes (CT-RULE-1), so it gets no markers: an older version's defaults are written in its upgrade step to the next version (CT-RULE-3).
  - Changing a marker, or its value, is a new version.
