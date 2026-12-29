# Formula rendering

GCode uses Untie v0.5.3 under the MIT license for TeX parsing, OpenType MATH
layout and vector outlines. See `../go/untie-MIT.txt` and `../go/untie-NOTICE.txt`.
The bidirectional text implementation uses go-typeset/bidi v0.3.1 under
`../go/go-typeset-bidi-BSD-3-Clause.txt`. System fonts used for text coverage
are supplied by the operating system.

The six unmodified mathematical OTF files from Zeron
`ab189159f10cf8e63c0502be75a59bbc487e0eaf` are Fira, STIX Two,
New Computer Modern, Libertinus, TeX Gyre Pagella and Euler Math.
Their original OFL and GUST documents are in `../fonts/`.
File hashes are recorded under `runtimeMathFonts` in
`internal/assets/manifest.json`.

The adjacent license files for mermaid-rs-renderer, usvg, fontdb, rustybuzz
and ttf-parser retain the original notices for the retired vector generator.
