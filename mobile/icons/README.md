# Phone icons

These SVGs are byte-for-byte copies of files in
`internal/assets/data/icons/` — the Solar line icon set (CC BY 4.0, attribution
in `internal/assets/data/THIRD_PARTY_NOTICES.zeron.md`). They are copied rather
than imported so the phone build does not embed the desktop's full artwork
directory (about 8 MB of fonts, diagrams and brand images).

Do not redraw one here. Add a name to `../icons.go`'s callers and copy the
existing file, so the same command wears the same drawing on both screens.
