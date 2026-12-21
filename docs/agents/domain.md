# Domain Docs

How engineering skills should consume this repository's domain documentation.

## Before exploring, read these

- `GLOSSARY.md` at the repository root.
- Relevant ADRs under `docs/adr/`.

If these files do not exist, proceed without treating their absence as an error. The domain-modeling skill creates them lazily when terms or decisions are resolved.

## File structure

This is a single-context repository:

```text
/
├── GLOSSARY.md
├── docs/adr/
└── src/
```

## Use the glossary vocabulary

Use terms defined in `GLOSSARY.md` in issue titles, refactor proposals, hypotheses, and test names. If a required concept is missing, flag it for domain modeling rather than silently inventing a competing term.

## ADR conflicts

If an output contradicts an existing ADR, surface the conflict explicitly instead of silently overriding it.
