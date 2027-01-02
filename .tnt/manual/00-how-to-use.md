# How to use the TNT engineering manual

This manual is a large, on-demand field guide for humans and AI agents. It is not a skill: it is not loaded into the model context automatically. Instead, start at an index, narrow down with the index and symptom keywords, and open only the pages you need.

## Layout

```
~/.tnt/manual/          (installed copy; shipped in the release .tnt payload)
  INDEX.md              root index: domains, symptom finder, common entry points
  index.json            compact machine metadata index for fast search (no page bodies)
  00-how-to-use.md      this page
  _TEMPLATE.md          page template used by contributors
  <domain>/
    INDEX.md            domain index: every page, title, symptoms and keywords
    INDEX.json          compact machine metadata for this domain
    <topic>.md          one self-contained troubleshooting or engineering guide
```

A project may also carry its own `.tnt/manual/` directory. Project pages are read first when both copies exist.

## Commands and tools

- AI: call the always-attached `Manual` tool with a symptom, error message, command or topic (and optionally a `domain`). It returns matching page paths and excerpts; read the page with the file reader before acting.
- TUI: `/manual` prints the root index; `/manual <topic or error>` asks the model to consult the manual through the `Manual` tool.
- Terminal: `tnt manual` prints the root index; `tnt manual <keywords>` and `tnt manual --domain <domain> <keywords>` search pages with paths and excerpts.

## For humans

1. Open `INDEX.md` or the domain index (`<domain>/INDEX.md`).
2. Search the symptom or tool name with your editor or `rg`:
   ```sh
   rg -n -i "permission denied|port already in use" ~/.tnt/manual
   ```
3. Open the linked page and follow **Stop the bleeding** before trying fixes.
4. Run the **Verify the fix** checks before calling the problem solved.

## For AI agents

1. When the user asks about a toolchain, OS, development environment, software engineering practice or an error message, call the `Manual` tool with the symptom, tool name or question. With no query it returns the root index; with a query it searches the compact JSON metadata index (`index.json`) and returns up to five matching page paths with short excerpts. The full manual is never loaded into context, and only the chosen Markdown page is read; if `index.json` is missing or only body text matches, the tool scans pages locally without sending them to the model.
2. Read the returned page with the file reader before recommending actions. If more than one page matches, read the domain `INDEX.md` to choose.
3. Apply the page's **Stop the bleeding** steps first when the situation is risky, then the investigation and safe default solution. Never skip verification or rollback planning.
4. Cite the manual page path you used and say which steps you actually verified. Do not invent commands that are not in the manual or the project.
5. If the manual has no matching page, say so and continue with normal investigation instead of forcing an unrelated page.

## Page contract

Every page starts with YAML frontmatter (`title`, `domain`, `tags`, `symptoms`, `risk`) and follows the section order in `_TEMPLATE.md`: when to use, 30-second triage, stop the bleeding, root cause and investigation, solutions, verify, rollback and aftercare, common mistakes, official documentation, related pages. Commands are copy-pasteable and safe by default; destructive actions carry a clear warning. Each domain also ships an `INDEX.md` for humans and an `INDEX.json` for the search index; `official-docs/` collects verified official documentation links.

## Updating

The manual ships with the TNT release `.tnt` payload. `scripts/install.sh` (and `/update`, which runs the same installer) refreshes the installed manual from the release archive. Keep custom notes in separate files; shipped pages may be replaced on update. After adding or editing pages in the repository, run `python3 scripts/build-manual-index.py` to rebuild `index.json` and each domain's `INDEX.json`.
