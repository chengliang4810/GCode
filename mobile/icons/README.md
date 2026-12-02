# Phone icons

The shared SVGs are byte-for-byte copies of files in
`internal/assets/data/icons/` — the Solar line icon set (CC BY 4.0, attribution
in `internal/assets/data/THIRD_PARTY_NOTICES.zeron.md`). They are copied rather
than imported so the phone build does not embed the desktop's full artwork
directory (about 8 MB of fonts, diagrams and brand images).

Reuse the shared artwork for matching commands. The mobile reference uses
its own `conversations`, `pairing`, `security-lock`, `appearance-palette`,
`language`, and `type-size` glyphs, drawn on the same 24-unit grid.
