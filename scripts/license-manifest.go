//go:build ignore

// License-manifest inventories reviewed local texts; it never downloads or
// invents a license. New files require an explicit source mapping below.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gcode/scripts/licenseresources"
)

const reference = "Zeron@ab189159f10cf8e63c0502be75a59bbc487e0eaf/"
const mygo = "github.com/egoist/mygo@v1.0.0-beta.20/"
const ghostty = "https://raw.githubusercontent.com/ghostty-org/ghostty/befcdfd2c3a1cb24d9ec886e93c95b2b5daa7028/"
const uucode = "https://raw.githubusercontent.com/jacobsandlund/uucode/9d55524551411b493cca41ca06363625d90aff1e/"
const wuffs = "https://raw.githubusercontent.com/google/wuffs-mirror-release-c/7411f488fe2e2c205c3d3b3d28638b7356522930/"

var origins = map[string]string{
	"go/x-crypto-PATENTS.txt":          "golang.org/x/crypto@v0.62.0/PATENTS (local module cache)",
	"go/x-crypto-BSD-3-Clause.txt":     "golang.org/x/crypto@v0.62.0/LICENSE (local module cache)",
	"voice/ort-LICENSE.txt":            "https://github.com/microsoft/onnxruntime/blob/main/LICENSE",
	"voice/sherpa-LICENSE.txt":         "https://github.com/k2-fsa/sherpa-onnx/blob/v2.0.1/LICENSE",
	"go/x-mobile-PATENTS.txt":          "golang.org/x/mobile@v0.0.0-20261210021432-8278c22f72ca/PATENTS (local module cache)",
	"go/google-uuid-LICENSE.txt":       "github.com/google/uuid@v1.6.0/LICENSE",
	"go/go-difflib-LICENSE.txt":        "github.com/pmezard/go-difflib@v1.0.0/LICENSE",
	"go/pion-datachannel-LICENSE.txt":  "github.com/pion/datachannel@v1.6.4/LICENSE",
	"go/pion-dtls-v3-LICENSE.txt":      "github.com/pion/dtls/v3@v3.1.16/LICENSE",
	"go/pion-ice-v4-LICENSE.txt":       "github.com/pion/ice/v4@v4.4.10/LICENSE",
	"go/pion-interceptor-LICENSE.txt":  "github.com/pion/interceptor@v0.1.53/LICENSE",
	"go/pion-logging-LICENSE.txt":      "github.com/pion/logging@v0.2.4/LICENSE",
	"go/pion-mdns-v2-LICENSE.txt":      "github.com/pion/mdns/v2@v2.2.2/LICENSE",
	"go/pion-randutil-LICENSE.txt":     "github.com/pion/randutil@v0.1.0/LICENSE",
	"go/pion-rtcp-LICENSE.txt":         "github.com/pion/rtcp@v1.2.21/LICENSE",
	"go/pion-rtp-LICENSE.txt":          "github.com/pion/rtp@v1.10.6/LICENSE",
	"go/pion-sctp-LICENSE.txt":         "github.com/pion/sctp@v1.12.3/LICENSE",
	"go/pion-sdp-v3-LICENSE.txt":       "github.com/pion/sdp/v3@v3.0.20/LICENSE",
	"go/pion-srtp-v3-LICENSE.txt":      "github.com/pion/srtp/v3@v3.1.3/LICENSE",
	"go/pion-stun-v4-LICENSE.txt":      "github.com/pion/stun/v4@v4.0.1/LICENSE",
	"go/pion-transport-v5-LICENSE.txt": "github.com/pion/transport/v5@v5.1.7/LICENSE",
	"go/pion-turn-v5-LICENSE.txt":      "github.com/pion/turn/v5@v5.1.4/LICENSE",
	"go/pion-webrtc-v4-LICENSE.txt":    "github.com/pion/webrtc/v4@v4.2.30/LICENSE",
	"go/wlynxg-anet-LICENSE.txt":       "github.com/wlynxg/anet@v0.0.5/LICENSE",
	"go/x-time-LICENSE.txt":            "golang.org/x/time@v0.14.0/LICENSE",
	"go/x-mobile-LICENSE.txt":          "golang.org/x/mobile@v0.0.0-20261210021432-8278c22f72ca/LICENSE (local module cache)",
	"go/win-LICENSE.txt":               "github.com/lxn/win@v0.0.0-20210218163916-a377121e959e/LICENSE (local module cache)",
	"go/screenshot-LICENSE.txt":        "github.com/kbinani/screenshot@v0.0.0-20250624051815-089614a94018/LICENSE (local module cache)",
	"alma/IoskeleyMono-LICENSE.txt":    "https://github.com/ahatem/IoskeleyMono/blob/main/LICENSE",
	"alma/JetBrainsMono-OFL.txt":       "yetone/alma e5e84ba58 desktop-native/internal/theme/assets/JetBrainsMono-OFL.txt",
	"alma/MIT.txt":                     "yetone/alma e5e84ba58 LICENSE",

	"pi/LICENSE.txt":             "pi@ab8c4924274829eadad7d0187ba53a4b66b47bac/LICENSE (local source)",
	"go/moego-MIT.txt":           "github.com/MoeForge/moego@v0.1.0-alpha.6/LICENSE (local module cache)",
	"native/ripgrep-MIT.txt":     "internal/ripgrep/LICENSE-MIT (ripgrep 15.2.0)",
	"go/x-term-PATENTS.txt":      "golang.org/x/term@v0.49.0/PATENTS (local module cache)",
	"go/x-term-BSD-3-Clause.txt": "golang.org/x/term@v0.49.0/LICENSE (local module cache)",
	"go/qrcode-MIT.txt":          "github.com/skip2/go-qrcode@v0.0.0-20200617195104-da1b6568686e/LICENSE (local module cache)",
	"go/cron-MIT.txt":            "github.com/robfig/cron/v3@v3.0.1/LICENSE (local module cache)",

	"icons/Lobe-Icons-MIT.txt":                           "https://raw.githubusercontent.com/lobehub/lobe-icons/9d10f0e9ea1b1491a5cf72a169861a29c8fdd83b/LICENSE (verbatim source)",
	"go/fyne-image-LICENSE.txt":                          "github.com/fyne-io/image@v0.1.1/LICENSE (local module cache)",
	"go/fyne-ico-LICENSE-reader.txt":                     "github.com/fyne-io/image@v0.1.1/ico/LICENSE-reader (local module cache)",
	"go/fyne-ico-LICENSE-writer.txt":                     "github.com/fyne-io/image@v0.1.1/ico/LICENSE-writer (local module cache)",
	"go/gobmp-COPYING.txt":                               "github.com/jsummers/gobmp@v0.0.0-20230614200233-a9de23ed2e25/COPYING.txt (local module cache)",
	"go/yaml-v3-LICENSE.txt":                             "go.yaml.in/yaml/v3@v3.0.6/LICENSE (local module cache)",
	"go/yaml-v3-NOTICE.txt":                              "go.yaml.in/yaml/v3@v3.0.6/NOTICE (local module cache)",
	"go/regexp2-MIT.txt":                                 "github.com/dlclark/regexp2@v1.12.0/LICENSE (local module cache)",
	"go/jsonschema-Apache-2.0.txt":                       "github.com/santhosh-tekuri/jsonschema/v6@v6.0.3/LICENSE (local module cache)",
	"go/regexp2-ATTRIB.txt":                              "github.com/dlclark/regexp2@v1.12.0/ATTRIB (local module cache; includes upstream Microsoft/Go/Mono attribution)",
	"models-dev/LICENSE.txt":                             "https://raw.githubusercontent.com/anomalyco/models.dev/dev/LICENSE (retrieved 2026-10-30)",
	"go/Go-runtime-PATENTS.txt":                          "go1.27.5 selected toolchain/PATENTS",
	"go/x-image-PATENTS.txt":                             "golang.org/x/image@v0.49.0/PATENTS (local module cache)",
	"go/x-net-PATENTS.txt":                               "golang.org/x/net@v0.65.0/PATENTS (local module cache)",
	"go/x-text-PATENTS.txt":                              "golang.org/x/text@v0.45.0/PATENTS (local module cache)",
	"go/x-sys-PATENTS.txt":                               "golang.org/x/sys@v0.51.0/PATENTS (local module cache)",
	"go/x-sys-BSD-3-Clause.txt":                          "golang.org/x/sys@v0.51.0/LICENSE (local module cache)",
	"go/untie-MIT.txt":                                   "github.com/caelyreth/untie@v0.5.3/LICENSE-MIT (local module cache)",
	"go/untie-NOTICE.txt":                                "github.com/caelyreth/untie@v0.5.3/NOTICE (local module cache)",
	"go/go-typeset-bidi-BSD-3-Clause.txt":                "github.com/go-typeset/bidi@v0.3.1/LICENSE (local module cache)",
	"README.md":                                          "project-maintained component/source index; no substituted license terms",
	"open-claude-ui/LICENSE.txt":                         "https://github.com/Caho1/open-claude-ui/blob/c89e1b38cfe49412964b567f762ced95b82ab3a7/LICENSE",
	"OPEN-ITEMS.md":                                      "project-maintained unresolved provenance inventory; no license grant",
	"zeron/LICENSE.txt":                                  reference + "LICENSE",
	"mygo/LICENSE.txt":                                   mygo + "LICENSE (fixed local source copy)",
	"mygo/loading-NOTICE.md":                             mygo + "plugins/loading/NOTICE.md (verbatim local source)",
	"fonts/Geist-OFL.txt":                                reference + "crates/ui/assets/fonts/licenses/Geist-OFL.txt",
	"fonts/Geist-NOTICE.md":                              reference + "crates/ui/assets/fonts/licenses/THIRD_PARTY_NOTICES.md",
	"fonts/GUST-font-metadata.json":                      "verbatim sfnt name-table fields from the two reference GUST OTFs; paths and font hashes recorded inside",
	"fonts/LPPL-1.3c.txt":                                "https://www.latex-project.org/lppl/lppl-1-3c.txt",
	"icons/CC-BY-4.0.txt":                                "https://creativecommons.org/licenses/by/4.0/legalcode.txt",
	"icons/Solar-ATTRIBUTION.md":                         reference + "crates/ui/src/icons.rs attribution, with replica drawing changes stated",
	"icons/Symbols-LICENSE.txt":                          reference + "crates/ui/assets/file-icons/LICENSE.symbols",
	"themes/Zeron-theme-adaptations-NOTICES.md":          reference + "THIRD_PARTY_NOTICES.md, complete Bundled theme palette adaptations section",
	"themes/iTerm2-Color-Schemes-MIT.txt":                mygo + "plugins/terminal/ghostty_themes.go, original complete license comment with comment markers removed",
	"go/Go-runtime-BSD-3-Clause.txt":                     "go1.27.5 selected toolchain/LICENSE",
	"go/purego-Apache-2.0.txt":                           "github.com/ebitengine/purego@v0.11.3/LICENSE (local module cache)",
	"go/go-text-typesetting-LICENSE.txt":                 "github.com/go-text/typesetting@v0.3.5/LICENSE (local module cache)",
	"go/go-text-harfbuzz-MIT.txt":                        "github.com/go-text/typesetting@v0.3.5/harfbuzz/LICENSE (local module cache)",
	"go/go-text-typesetting-utils-test-only-LICENSE.txt": "github.com/go-text/typesetting-utils@v0.0.0-20260419141703-4ffe8874dabc/LICENSE (local module cache; test only)",
	"go/x-image-BSD-3-Clause.txt":                        "golang.org/x/image@v0.49.0/LICENSE (local module cache)",
	"go/x-net-BSD-3-Clause.txt":                          "golang.org/x/net@v0.65.0/LICENSE (local module cache)",
	"go/x-text-BSD-3-Clause.txt":                         "golang.org/x/text@v0.45.0/LICENSE (local module cache)",
	"native/Ghostty-MIT.txt":                             ghostty + "LICENSE",
	"native/ghostty-vt-manifest.json":                    mygo + "plugins/terminal/mygo-plugin.json (verbatim local source)",
	"native/PROVENANCE.md":                               "project-maintained source inspection record; pinned Ghostty build source paths recorded inside",
	"native/uucode-LICENSE.md":                           uucode + "LICENSE.md",
	"native/uucode-Bjoern-Hoehrmann-MIT.txt":             uucode + "licenses/LICENSE_Bjoern_Hoehrmann",
	"native/uucode-Unicode.txt":                          uucode + "licenses/LICENSE_unicode",
	"native/Highway-Apache-2.0.txt":                      "https://raw.githubusercontent.com/google/highway/66486a10623fa0d72fe91260f96c892e41aceb06/LICENSE",
	"native/simdutf-9.0.0-MIT.txt":                       "https://raw.githubusercontent.com/simdutf/simdutf/v9.0.0/LICENSE-MIT",
	"native/simdutf-9.0.0-Apache-2.0.txt":                "https://raw.githubusercontent.com/simdutf/simdutf/v9.0.0/LICENSE-APACHE",
	"native/Wuffs-MIT.txt":                               wuffs + "LICENSE-MIT",
	"native/Wuffs-Apache-2.0.txt":                        wuffs + "LICENSE-APACHE",
	"renderers/PROVENANCE.md":                            "project-maintained renderer notices and runtime font inventory",
	"renderers/mermaid-rs-renderer-0.3.1-MIT.txt":        "mermaid-rs-renderer-0.3.1/LICENSE (local Cargo registry)",
	"renderers/usvg-0.46.0-MIT.txt":                      "usvg-0.46.0/LICENSE-MIT (local Cargo registry)",
	"renderers/usvg-0.46.0-Apache-2.0.txt":               "usvg-0.46.0/LICENSE-APACHE (local Cargo registry)",
	"renderers/fontdb-0.23.0-MIT.txt":                    "fontdb-0.23.0/LICENSE (local Cargo registry)",
	"renderers/ttf-parser-0.25.1-MIT.txt":                "ttf-parser-0.25.1/LICENSE-MIT (local Cargo registry)",
	"renderers/ttf-parser-0.25.1-Apache-2.0.txt":         "ttf-parser-0.25.1/LICENSE-APACHE (local Cargo registry)",
	"renderers/rustybuzz-0.20.1-MIT.txt":                 "rustybuzz-0.20.1/LICENSE (local Cargo registry)",
	"artwork/image-thumbnail-MIT.txt":                    "GCode@4a1a3280/internal/assets/data/artifacts/notices/image-thumbnail.MIT (verbatim supplied source text)",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	root := filepath.Join("resources", "licenses")
	manifest := licenseresources.Manifest{SchemaVersion: 1}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("license symlink: %s", path)
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "manifest.json" {
			return nil
		}
		origin := origins[rel]
		if strings.HasPrefix(rel, "fonts/OFL-") || rel == "fonts/GUST-FONT-LICENSE.txt" {
			origin = reference + "crates/zatex/fonts/" + filepath.Base(rel)
		}
		if origin == "" {
			return fmt.Errorf("license resource has no reviewed source mapping: %s", rel)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(data)
		manifest.Files = append(manifest.Files, licenseresources.File{Path: rel, Bytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:]), Source: origin})
		return nil
	})
	if err != nil {
		return err
	}
	notice, err := os.ReadFile(filepath.Join("resources", "THIRD_PARTY_NOTICES.md"))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(notice)
	manifest.NoticeSHA256 = hex.EncodeToString(digest[:])
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), append(data, '\n'), 0644); err != nil {
		return err
	}
	_, err = licenseresources.VerifyTree("resources")
	if err == nil {
		fmt.Printf("Inventoried %d reviewed license resources.\n", len(manifest.Files))
	}
	return err
}
