# Formula rendering

GCode uses the go-latex AST and symbol tables with native Go layout code.
The license is in `../go/go-latex-BSD-3-Clause.txt`.

The six unmodified mathematical OTF files from Zeron
`ab189159f10cf8e63c0502be75a59bbc487e0eaf` are Fira, STIX Two,
New Computer Modern, Libertinus, TeX Gyre Pagella and Euler Math.
Their original OFL and GUST documents are in `../fonts/`.
File hashes are recorded under `runtimeMathFonts` in
`internal/assets/manifest.json`.

The adjacent license files for mermaid-rs-renderer, usvg, fontdb, rustybuzz
and ttf-parser retain the original notices for the retired vector generator.
