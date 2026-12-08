# Editions

An **edition** is f10's plugin under a name and a skill set of its own, such as `acme` with `/acme:plan` and no `review`.
`f10 edition build` renders the plugin source into a plugin directory for one edition.
The default edition is `f10` with every skill.

## The source

The source is the plugin's own tree: `skills/`, `steps/`, `conventions/`, `modes/`, `hooks/hooks.json`, `.claude-plugin/plugin.json` and `bin/`.
It is written as the default edition, so it is plain markdown that the repo root serves as the live plugin today.
A build of the default edition matches the source byte for byte, apart from the fence lines below and the `.edition` file that marks a build.

### The name

The name is not marked, because the source writes the default name `f10` where an edition writes its own.
The build rewrites it by context:

- `/f10:` is the skill prefix, so it becomes `/<name>:` everywhere.
- The standalone word `f10` becomes `<name>`.
  That covers the CLI in code (`f10 task read`) and the hooks matcher (`"f10:.*"`).
  It also covers `plugin.json`'s `name` and the product name in prose (`# f10 · plan`).
- The word stays `f10` inside an identifier, because the repo format and the runtime files are shared by every edition:
  - after a letter, a digit, `.`, `/`, `-` or `_`: `.f10/`, `bin/f10`, `~/.claude/f10`, `amberpixels/f10`
  - before a letter, a digit, `-`, `_`, `/` or `@`: `f10-state.sh`, `f10@amberpixels`
  - before a `.` that is followed by a letter or a digit: `f10.FT-716`, whereas a sentence's full stop (`run f10.`) does not count
  - in uppercase: `F10_ROOTS`

So write a path, a script name or a repo name with its separators, and write the bare word only where an edition should show its own name.
The probe-edition test (`cli/internal/edition/build_test.go`) builds an `acme` edition over the real source and fails on any `f10` left outside an identifier, with its file and line.

### Conditionals

A line that holds only when the edition keeps a skill goes between fences, each on a line of its own:

```markdown
<!-- edition: if review -->
Then run the **review** step.
<!-- edition: else -->
The change opens as a PR with no review.
<!-- edition: end -->
```

- `if <skill> [<skill>...]` keeps its lines when the edition keeps every skill named.
- `if not <skill>` keeps its lines when the edition cuts that skill.
- `else` flips the branch once, and `end` closes it.
- Fences nest.
- The fence lines never reach the output, the default edition's included.
- A fence is alone on its line, so `<!-- edition:` after other text on a line fails the build.
- Markdown shows an HTML comment as nothing, so the source still reads as plain prose.
- Only a comment that opens with `<!-- edition:` is a fence, and every other comment passes through.

A fence works on whole lines, because the prose writes one sentence per line, so a conditional clause gets a line of its own.
The build fails on a fence it cannot read, and names the file and the line.
A fence cannot be read when it has:

- an unknown skill
- an `if` that never ends
- an `else` or `end` with no `if`
- a second `else`
- any other `<!-- edition:` comment

## The build

`f10 edition build [--name NAME] [--skills LIST] [--source DIR] [--out DIR]` writes:

- `skills/<skill>/` for each kept skill, rendered.
  A cut skill's directory is left out.
- `steps/`, `conventions/` and `modes/`, every file, rendered.
- `hooks/hooks.json` and `.claude-plugin/plugin.json`, rendered as text and then parsed, so a render that breaks either fails the build.
  They are never re-encoded, so their key order and indentation stay as written.
- `bin/`, copied byte for byte with its mode bits.

`marketplace.json` is not written.

The out directory is replaced whole.
The build writes into a temporary directory beside it and swaps it in, so a failed build leaves the previous one as it was.
Every build writes an `.edition` file holding the edition's name, which marks the directory as a build.
The build refuses an out that holds the source or sits inside a directory the build reads.
It compares directories by identity, so a symlink or a case-insensitive filesystem cannot hide the source.
It also refuses a non-empty out with no `.edition` file, because that is not a previous build, even when it holds a `plugin.json` of its own.
The default out is `<source>/dist/<name>`, which `.gitignore` keeps out of git.

## What a build is today

The repo root is still the installed plugin (`marketplace.json`'s `"source": "."`).
A built default edition holds the plugin's own parts as the root serves them, and nothing else of the repo.
The `docs/` files the prose links to are left out, and so is `cli/`, so its `bin/f10` shim can download a release binary but cannot build one from source.

A build under another name is a preview of the rendered prose and cannot be installed yet.
Its prose calls `acme task read`, but `bin/` holds only `bin/f10`, and its hooks still run `bin/f10 hook`.
The binary also still names itself `f10` in its help, its errors and the skill prefix it types into agents.
The executable's name and the runtime's identity per edition belong to [FT-721: Read the edition at startup and derive every visible name from it](https://github.com/amberpixels/f10/issues/721).
