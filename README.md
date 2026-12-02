# stativ

stativ turns a list of Git repositories into a static website: an index, a file
table for each repository, rendered READMEs, syntax-highlighted blobs, a commit
log with diffs, and ZIP archives. The output is plain HTML, CSS and JavaScript;
nothing runs at request time.

## Why

The existing static generators each left something out. stagit does not render
Markdown and has no diff view. pgit renders Markdown but leaves relative links
broken. repo-renderer looks good but drops commit history. stativ keeps all
three: Markdown READMEs with working links, a real commit log with diffs, and a
plain static tree.

## Install

Go 1.26 and `git` on `PATH` are required. The build is CGO-free.

```sh
go install github.com/omerdduran/stativ@latest
```

A repository list is one line per repository: name, local path and description,
separated by tabs. Blank lines and lines starting with `#` are ignored. The
branch is read from each repository's `HEAD`.

```tsv
demo	../demo	A small demo repository.
notes	../notes	Notes rendered as static pages.
```

Render the list and serve the result:

```sh
stativ -out www -repos repos.tsv
python3 -m http.server 8000 -d www
```

## Flags

| flag | default | meaning |
| --- | --- | --- |
| `-out` | `www` | output directory |
| `-repos` | `repos.tsv` | repository list |
| `-site` | `Code` | site title: the index heading and the breadcrumb root |
| `-owner` | *(empty)* | appended to the index and repository page titles as ` — <owner>` when set |
| `-home` | `/` | href for the `Home` breadcrumb; empty hides it |
| `-footer` | *(empty)* | path to an HTML fragment for the footer, inserted verbatim; empty renders `<p>Generated with stativ.</p>` |
| `-star` | `false` | render the star mark in the footer |
| `-clone` | *(empty)* | clone URL template, e.g. `https://example.com/git/{repo}.git`; empty hides the clone box |
| `-base` | *(empty)* | URL prefix for every generated link, e.g. `/code` for a copy mounted under a prefix |

`-home` takes an absolute URL or a path. A path is placed under `-base`; an
absolute URL is used as given. `-clone` must point at a dumb-HTTP bare
repository; stativ does not publish the `.git` directory.

## Output layout

```
<out>/index.html
<out>/assets/style.css, ui.js, fonts/, syntax-dark.css
<out>/<repo>/index.html
<out>/<repo>/tree/<branch>/<dir>/index.html
<out>/<repo>/blob/<branch>/<path>/index.html
<out>/<repo>/raw/<branch>/<path>
<out>/<repo>/log/index.html
<out>/<repo>/commit/<sha>/index.html
<out>/<repo>/archive/<repo>-<branch>.zip
```

Every page lives in a directory with an `index.html`, so no URL rewriting is
needed. Directory URLs must end in `/`.

## Serving

Any static file server works. The clone command is optional: without `-clone`
the repository page keeps the ZIP download and drops the clone box. With
`-clone`, the template's `{repo}` is replaced by the repository name.

Markdown is rendered with goldmark's default renderer: raw HTML in a README is
not rendered. stativ reads the repositories listed in `repos.tsv` and writes
files under `-out`; it does not serve requests or execute repository content.

## Status

Prototype. It renders the tip of one branch per repository, with no pagination,
search or extra-branch browsing. The file table runs one `git log -1` per path,
which is fine for small repositories and slow for large ones. Unit tests cover
URL building, hunk and diff parsing, licence detection, and the default output;
the HTML has no snapshot tests.

The stylesheet, scripts and fonts are embedded in the binary. Four Go files are
the whole program, so a fork is one `go build` away.

## Licence

MIT. Inter and Lora are bundled under the SIL Open Font License 1.1; the licence
text is in `fonts/OFL.txt`.
