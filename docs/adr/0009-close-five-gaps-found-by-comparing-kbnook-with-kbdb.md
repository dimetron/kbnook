---
type: ADR
title: Close five gaps found by comparing kbnook with kbdb
description: "We close five of these gaps, in this order, adding no MCP tool and no dependency."
tags: [adr]
status: stable
generated: { by: claude-code/opus-5.5, at: 2026-12-24T02:49:16Z }
adr_status: accepted
---

# Context

kbdb (`@dikolab/kbdb` 1.0.3, AGPL-3.0) is a closely comparable project: a file-based knowledge base for agents, served as a CLI and an MCP server, with no database server. It is much larger than kbnook (30 MCP tools, 33 commands, a background daemon, a WebAssembly search engine) and stores knowledge as sections split out of imported documents, where kbnook stores whole notes that agents write. We compared its documented features with ours to find what kbnook lacks and would be worse without. Only ideas are taken; its licence rules out its code.

What kbdb has that kbnook does not:

| kbdb feature | kbnook today |
|---|---|
| Capture policy in the MCP handshake: what to store, what not to store, correct instead of duplicating | instructions say when to write, nothing about what to leave out |
| Revision history: a replaced section is retired, not deleted, and `history` walks the chain | `note_write`, `note_edit` and `note_delete` destroy the previous content; only the log line survives |
| BM25F ranking with synonyms and stemming; a confidence per hit and an "unanswered" verdict | hits ranked by number of matched terms, then fixed field weights; no term rarity ([ADR 4](/adr/0004-search-lexically-in-memory-without-embeddings.md)) |
| `check`, `gc`, `rebuild`: verify integrity and regenerate derived files | none; a hand-edited bundle can have a stale index, broken links or bad frontmatter and nothing reports it |
| Search across several databases in one call, each hit naming its source | one notebook per call, so an agent with its own and a shared notebook searches twice |
| Near-duplicate warning when learning something already stored | none; the same fact can be written under two IDs |
| Vector and hybrid search, reranking, contradiction reports, consolidation proposals | none |
| Typed neighbourhood edges (parent, sibling, references, similar) | untyped links and backlinks ([ADR 7](/adr/0007-expose-the-link-graph-and-define-no-ontology.md)) |
| Auto-capture through MCP sampling | none |
| Retrieval evaluation, query log and a `gaps` report | none |
| Export and import for sync; bulk import of a directory of documents | none; a notebook is already a directory of plain files |
| Stored skills and agent profiles, served as MCP prompts | none |

The constraints that decide what to take are already recorded: ten tools ([ADR 5](/adr/0005-keep-the-mcp-surface-to-ten-tools.md)), no embedding model and no index files (ADR 4), plain OKF bundles on a blob store ([ADR 3](/adr/0003-store-notebooks-as-versioned-blobs-on-a-filesystem-or-s3.md)), and a shell command for anything a person needs ([ADR 8](/adr/0008-offer-every-tool-as-a-shell-command-too.md)).

# Decision

We close five of these gaps, in this order, adding no MCP tool and no dependency. Each is built and released on its own.

1. **Capture policy.** *Built on 2026-12-24, as part of [ADR 10](/adr/0010-shape-the-surface-for-2026-clients-and-add-a-search-index.md).* The server instructions and the `note_write`, `note_edit` and `note_search` descriptions say what a notebook is for in the same words: search before answering; an empty search result is a gap to investigate, not a fact; store decisions, corrections and what cost effort to find; do not store what the code or its docs already say, summaries of the conversation, guesses or secrets; fix a wrong note in place instead of writing a second one. The sentences live in one constant that every surface quotes, with a test that they do.

2. **Revision history.** *Built on 2026-12-29.* A write, edit or delete keeps the content it replaces, under `history/<notebook>/<note-id>/<time>-<version>.md`, outside the bundle so the bundle stays plain OKF. The newest 20 revisions of a note are kept. `note_read` takes a `version` argument and returns the list of earlier revisions; a deleted note is still readable by version and is restored by writing it again. The command line gets `note history <id>`. This removes the one way an agent can destroy memory by mistake.
   - The revision is kept **before** the change lands, so a change that fails keeps nothing extra and a change that succeeds can never lose the content it replaced. A failure to keep it fails the change; trimming past 20 only warns.
   - The timestamp in the key keeps nanoseconds. With a coarse clock two changes in one second would order by version hash, which is random.
   - `note_read` lists revisions from the stored keys, so the list costs no body reads; reading one returns its content with `historical: true`. A deleted note stops appearing in lists and searches but its revisions stay, and `note_read` on it names the version to read instead of only reporting it gone.
   - The content is stored as the note's own OKF document, so restoring a revision restores its tags, description and type, not only its body.

3. **A notebook check, as a command only.** *Built on 2026-12-29.* `kbnook notebook check` reports frontmatter that does not parse, links to missing notes, ADR numbers that are duplicated or skipped, supersession links that point one way only, stale notes, and an index that does not match the notes; `--fix` regenerates the index. It is not an MCP tool: it is maintenance for an operator or CI, and it is also how a directory of markdown copied into a bundle gets indexed.
   - A problem carries a kind a script can branch on, the note it is about where there is one, and one sentence: `frontmatter`, `link`, `adr-numbers`, `supersession`, `stale`, `index`. A gap in the ADR numbers is about no one note, so it is reported first with no note ID.
   - Each kind is a rule already written down elsewhere and never enforced: OKF's lifecycle for `status`, ADR 7 for links, the numbering `adr_create` maintains for decisions, and the two-sided supersession it records. The check reports them; it does not change them.
   - `--fix` regenerates only what the server derives, which is `index.md`. Everything else a check reports is about the notes themselves, which the server does not rewrite, so the operator or the agent that owns the notebook fixes it.
   - The command exits nonzero when it finds anything and zero when clean, so CI can gate on it; the sentinel that carries that exit is `cli.ErrFoundProblems`, which `main` turns into a silent exit because the command has already printed the findings.
   - A document that opens frontmatter and never closes it is now recorded at parse time (`Note.malformed`), since the parser reads it as a note whose body is the whole file and nothing else could notice the metadata was lost.
   - A missing index is reported only when there are notes to index. The server writes the index with the first note, so an empty notebook has none to be wrong; reporting it would fail CI on an untouched notebook.

4. **BM25F ranking.** *Built; amended on 2026-12-20 after reading how two other tools rank: X-Ray memory (trigram keyword channel, coverage gate, exact-title channel) and canopy (field-weighted BM25 computed per query, identifier splitting, graph-based boosts).* `note_search` keeps its arguments and ranks with BM25F over the same fields (title, tags, ID, description, body): rare terms count for more than common ones and long notes stop winning on length. The statistics are computed from the notes already loaded in memory, so there is still no index file. This replaces the matching and ranking rules in ADR 4 and nothing else in it.
   - **Whole words, folded.** A term matches a whole word, not text inside a word. Plural and common English endings are folded so "retry" finds "retries" and "deployed" finds "deploying".
   - **Identifiers by their parts.** Words are also split at the capital letters inside them and at `_` and `-`, so `writeIndex` and `note_search` are found by "index" and "search", and `RustFS` by "rustfs".
   - **Most of the terms.** A note must contain every term of a one- or two-term query and two thirds of a longer one. When no note does, the notes containing any term are returned, so a search is never empty while something matches. This ends any-term matching.
   - **A score from 0 to 1.** `score` is the share of the best possible score for the query; a note whose title is the query scores 1 and comes first.
   - **Backlinks.** A note that others link to gets up to a tenth more, growing with the logarithm of its backlinks.
   - **`matched_terms`** on every hit, so the caller sees a partial match as one.
   - **A fixed ranking test** (`TestSearchRanking`): queries with the note that must come first. A change to ranking is judged by it.

   Left for later, to add only if that test or real use shows the need: typo-tolerant matching by trigrams, and pulling in notes linked from the best hits (personalised PageRank).


5. **Search across notebooks and a duplicate hint.** *Built on 2026-12-21.* `note_search` accepts `notebooks`, a list of at most eight searched in one call, instead of `notebook`, with each hit naming its notebook as it already does; this ends the omission of cross-notebook search in ADR 5. Each notebook is ranked on its own, so a term is rare or common by that notebook's notes, and the hits are merged by score, which item 4 made comparable. When `note_write` creates a note, its result lists up to three existing notes as `similar`: those holding at least half of the words of the new title and description, best first, so the agent can merge instead of adding a duplicate. The hint is lexical, never blocks the write, and is left out if looking for it fails. The command line has both: `note search --notebooks a,b` and a `similar:` line after `note write`.

Not taken:

- **Vector or hybrid search, reranking, contradiction reports and consolidation proposals.** All need embeddings; ADR 4 stands. Revisit together if BM25F proves insufficient on real notebooks.
- **Typed edges and a "similar" neighbourhood.** ADR 7 stands.
- **Auto-capture through sampling.** Claude Code does not offer the capability, by kbdb's own measurement, so it would be inert for our main client.
- **Evaluation harness, query log and gaps report.** Worth having once there are notebooks with real use to measure. Item 4 has only a fixed ranking test over a notebook made for it.
- **Export, import and bulk learning.** A notebook is already a directory of diffable files or an S3 prefix: `git`, `cp` and `aws s3 sync` move it, and item 3 indexes what was copied in.
- **Stored skills and agents, MCP prompts and resources, a daemon.** Outside what a notebook is.

# Consequences

- Items 1 and 3 change no stored data and no tool schema. Item 4 changes which notes a query returns, their order, and `score` from an integer to a number between 0 and 1, and adds `matched_terms`; item 5 adds an optional argument and an output field; item 2 adds one optional argument and two output fields (`revisions`, `revisions_total`) plus `historical` on `note_read`. All are compatible for existing clients.
- Item 2 roughly doubles the writes of every change (one extra blob put, plus deletes when trimming to 20) and makes storage grow with edits, bounded per note. `store.FS` lists `history/` separately from `bundles/`, which the key layout already allows; a revision's key carries the timestamp down to nanoseconds, so revisions sort by age without reading them.
- History is not an audit trail: it is trimmed, and anyone who can write the store can remove it. On S3, bucket versioning remains the stronger guarantee.
- Item 4 makes ranking depend on the whole notebook, so adding notes can reorder old results. Suffix folding is English-only and will occasionally conflate unrelated words. A term no longer matches inside a word: "kube" does not find "kubernetes", which the old rule did. A long query can leave out a note that holds only its one rare term, because two thirds of the terms are required while any note has them.
- Item 5 multiplies the cost of a search by the number of notebooks named; the list is capped at eight.
- The command line gains two commands (`note history`, item 2, and `notebook check`, item 3), both built, that have no tool counterpart. ADR 8 requires a command for every tool, not the reverse.
- Each item is accepted by building it: this record moves to accepted when the first one ships, and an item that is dropped is struck here with the reason.
