# Third-party notices

GCode includes source artwork, fonts, palette adaptations,
native UI framework code, Go libraries and a terminal native library from the
projects identified below. Their original licenses and attribution are included
offline in `licenses/`. The original texts take precedence over this index.

- [Open Claude UI](https://github.com/Caho1/open-claude-ui) layout and motion references, MIT, copyright 2026 Caho1. See `licenses/open-claude-ui/LICENSE.txt`.
- Pi coding assistant prompt text: MIT, copyright 2026 Earendil Inc. See `licenses/pi/LICENSE.txt`.
- Zeron source material, artwork and rendering adapters: MIT, copyright 2026 Wing.
- MyGo v1.0.0-beta.20 with the `rcode-native-ui.65` patches is licensed under MIT,
  copyright 2026 MyGo contributors. See `licenses/mygo/LICENSE.txt`.
- MyGo's loading indicators follow loading-dev by Jakub Krehel. The original
  MIT notice is in `licenses/mygo/loading-NOTICE.md`.
- MyGo adapts Ebitengine's Kage shader compiler under Apache License 2.0.
  Copyright 2020 and 2022 The Ebiten Authors, copyright 2023 The Ebitengine
  Authors. See `licenses/go/purego-Apache-2.0.txt` for the full license.
- Geist and Geist Mono v1.7.2: SIL Open Font License 1.1, The Geist Project Authors.
- **Solar Icons by 480 Design**: Creative Commons Attribution 4.0 International.
  Imported SVGs retain their source bytes; native controls may resize or tint them.
- Symbols filename/folder icons: MIT, copyright 2020–22 Miguel Solorio. Dark-mode
  tint adaptations follow the Zeron source implementation.
- Theme adaptations: upstream project names, audited revisions, copyright notices,
  permission terms and the additional Shades of Purple condition are retained in
  `licenses/themes/Zeron-theme-adaptations-NOTICES.md`.
- go-difflib v1.0.0 by Patrick Mezard is used for line differences. Its license is in `licenses/go/go-difflib-LICENSE.txt`.
- Go 1.27.5 runtime, purego, go-text/typesetting and the Go x/crypto v0.62.0, x/image, x/net v0.65.0,
  x/sys v0.51.0 and x/text modules: their original license texts and HarfBuzz
  attribution are in `licenses/go/`.
- Skill and prompt frontmatter: `go.yaml.in/yaml/v3` v3.0.6, mixed MIT and Apache-2.0;
  original copyright/terms and Canonical notice are in `licenses/go/yaml-v3-LICENSE.txt`
  and `licenses/go/yaml-v3-NOTICE.txt`. The complete Apache-2.0 text is also included
  in `licenses/go/purego-Apache-2.0.txt`.
- Hook ECMAScript matcher expressions: `github.com/dlclark/regexp2` v1.12.0,
  MIT, copyright Doug Clark; original license and the complete Microsoft/Go/Mono
  attribution are in `licenses/go/regexp2-MIT.txt` and `licenses/go/regexp2-ATTRIB.txt`.
- Tool argument validation: `github.com/santhosh-tekuri/jsonschema/v6` v6.0.3,
  Apache-2.0; original license is in `licenses/go/jsonschema-Apache-2.0.txt`.
- Ghostty-VT native library: MIT at the exact source revision recorded by MyGo;
  the library manifest, known component notices and source details are in
  `licenses/native/`.
- MoeGo v0.1.0-alpha.6 (MIT), copyright 2026 Calcium-Ion. See `licenses/go/moego-MIT.txt`.
- Embedded ripgrep 15.2.0 is distributed under the MIT license, copyright
  2015 Andrew Gallant. See `licenses/native/ripgrep-MIT.txt`.
- Pairing QR codes use `github.com/skip2/go-qrcode` under the MIT license,
  copyright 2014 Tom Harwood. See `licenses/go/qrcode-MIT.txt`.
- Terminal support uses `golang.org/x/term`. The license and patent notice are
  in `licenses/go/x-term-BSD-3-Clause.txt` and `licenses/go/x-term-PATENTS.txt`.
- Schedule parsing uses `github.com/robfig/cron/v3`. Its MIT license is in
  `licenses/go/cron-MIT.txt`.
- Native formula layout uses Untie v0.5.3 under MIT and go-typeset/bidi
  v0.3.1 under BSD-3-Clause. See `licenses/go/untie-MIT.txt`,
  `licenses/go/untie-NOTICE.txt` and `licenses/go/go-typeset-bidi-BSD-3-Clause.txt`.
  Six unmodified mathematical OTF
  faces are embedded at runtime, under the OFL/GUST terms in `licenses/fonts/`.

- Models.dev metadata: bundled JSON from `https://models.dev/api.json`, retrieved
  2026-10-30; MIT, copyright 2025 models.dev. Original license is in
  `licenses/models-dev/LICENSE.txt`. It is used only to suggest custom model settings.

See `licenses/README.md` for versions and scope, `licenses/OPEN-ITEMS.md` for
unresolved attribution or distribution items, and `licenses/manifest.json` for
the SHA-256 inventory. This notice does not imply endorsement by the named projects.

Alma desktop palette and Windows refresh pacing adaptation © 2025-2026 yetone (MIT). See licenses/alma/MIT.txt. Ioskeley Mono and JetBrains Mono Nerd Font Mono are bundled under the SIL Open Font License (licenses/alma/).

## Local dictation

- Alma LocalASR and MyGo audio input adaptations, see licenses/alma and licenses/mygo.
- sherpa-onnx v2.0.1 (k2-fsa), Apache 2.0, and ONNX Runtime (Microsoft), MIT.
- SenseVoiceSmall, FunAudioLLM, int8 export csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17. Model use is subject to the upstream model terms.
