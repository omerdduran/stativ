# Third-party notices

stativ is distributed under the MIT License (see `LICENSE`). It includes or
depends on the following third-party works.

## Bundled fonts

The following font files are embedded in the stativ binary and published under
`assets/fonts/`:

- **Inter** (inter-400.woff2, inter-600.woff2)
  Copyright 2020 The Inter Project Authors
  (https://github.com/rsms/inter)
- **Lora** (lora-400.woff2, lora-600.woff2)
  Copyright 2011 The Lora Project Authors
  (https://github.com/cyrealtype/Lora-Cyrillic), with Reserved Font Name "Lora"

Both font families are licensed under the **SIL Open Font License, Version
1.1**. The complete license text is bundled at
`internal/render/assets/fonts/OFL.txt` and is not modified.

## Go module dependencies

The following modules are linked into the stativ binary:

- `github.com/alecthomas/chroma/v2` — MIT License — syntax highlighting.
- `github.com/yuin/goldmark` — MIT License — Markdown parsing/rendering.
- `github.com/yuin/goldmark-highlighting/v2` — MIT License — Markdown fenced
  code highlighting adapter for Chroma.
- `github.com/dlclark/regexp2/v2` — MIT License — indirect dependency of
  Chroma.

Their license texts are available from their respective module sources in the
Go module cache / `go.sum` verified module downloads. No CDN or remotely hosted
assets are used at runtime.

## Icons and artwork

The arrow SVG in the repository cards is a simple inline geometric SVG created
for stativ. The optional Sirius ASCII mark is part of stativ's original source
and design. No third-party icon libraries are bundled.

## Documentation screenshots

Screenshots under `docs/screenshots/` were generated from the synthetic demo
repositories produced by `scripts/demo.sh` in this repository. They contain no
personal data, real repositories or private filesystem paths.
