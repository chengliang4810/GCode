package mathrender

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"sync"

	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/font"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"
)

//go:embed fonts/*.otf
var fonts embed.FS

var faceFiles = map[string]string{
	"Fira Math":       "FiraMath-Regular.otf",
	"STIX Two":        "STIXTwoMath-Regular.otf",
	"Computer Modern": "NewCMMath-Book.otf",
	"Libertinus":      "LibertinusMath-Regular.otf",
	"Palatino":        "texgyrepagella-math.otf",
	"Euler":           "Euler-Math.otf",
}

type loadedFonts struct {
	engine *untie.Engine
	set    *untie.FontSet
}

func (f *loadedFonts) hasGlyph(r rune) bool {
	if _, ok := f.set.MapRune(font.MathFace, r); ok {
		return true
	}
	// The primary math face is followed by the configured fallback faces.
	for i := 0; i < f.set.FaceCount()-1; i++ {
		ref, _ := font.FallbackFace(i)
		if _, ok := f.set.MapRune(ref, r); ok {
			return true
		}
	}
	return false
}

var engines = func() map[string]func() (*loadedFonts, error) {
	all := make(map[string]func() (*loadedFonts, error), len(faceFiles))
	for family := range faceFiles {
		all[family] = sync.OnceValues(func() (*loadedFonts, error) {
			return newEngine(family)
		})
	}
	return all
}()

// System collections can be tens of MiB. Cache one combination of scripts
// and never scan the user's fonts for ordinary math.
var textEngine struct {
	sync.Mutex
	family string
	fonts  *loadedFonts
}

var ErrTextFont = errors.New("missing system font for formula text")

func engineFor(family string, symbols []rune) (*untie.Engine, error) {
	load := engines[family]
	if load == nil {
		return nil, fmt.Errorf("unknown math font %q", family)
	}
	base, err := load()
	if err != nil {
		return nil, err
	}
	slices.Sort(symbols)
	needed := slices.DeleteFunc(slices.Compact(symbols), base.hasGlyph)
	if len(needed) == 0 {
		return base.engine, nil
	}

	textEngine.Lock()
	defer textEngine.Unlock()
	if family == textEngine.family && !slices.ContainsFunc(needed, func(r rune) bool { return !textEngine.fonts.hasGlyph(r) }) {
		return textEngine.fonts.engine, nil
	}
	fm := fontscan.NewFontMap(log.New(io.Discard, "", 0))
	if err := fm.UseSystemFonts(""); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTextFont, err)
	}
	fm.SetQuery(fontscan.Query{Families: []string{"Microsoft YaHei", "PingFang SC", "Noto Sans CJK SC", "Noto Sans SC", "Source Han Sans SC", "WenQuanYi Micro Hei", "SimHei", "SimSun", "Malgun Gothic", "Segoe UI", "Arial"}})
	var locations []fontscan.Location
	var faces []untie.FontFace
	for _, r := range needed {
		fm.SetScript(language.LookupScript(r))
		face := fm.ResolveFace(r)
		if face == nil {
			return nil, fmt.Errorf("%w: %U", ErrTextFont, r)
		}
		if _, ok := face.NominalGlyph(r); !ok {
			return nil, fmt.Errorf("%w: %U", ErrTextFont, r)
		}
		location := fm.FontLocation(face.Font)
		if slices.Contains(locations, location) {
			continue
		}
		locations = append(locations, location)
		data, err := os.ReadFile(location.File)
		if err != nil {
			return nil, err
		}
		faces = append(faces, untie.FontFace{Bytes: data, Index: int(location.Index)})
	}
	loaded, err := newEngine(family, faces...)
	if err != nil {
		return nil, err
	}
	textEngine.family, textEngine.fonts = family, loaded
	return loaded.engine, nil
}

func newEngine(family string, extra ...untie.FontFace) (*loadedFonts, error) {
	data, err := fonts.ReadFile("fonts/" + faceFiles[family])
	if err != nil {
		return nil, err
	}
	config := untie.FontSetConfig{Math: untie.FontFace{Bytes: data}}
	for _, other := range []string{"STIX Two", "Computer Modern"} {
		if other == family {
			continue
		}
		data, err := fonts.ReadFile("fonts/" + faceFiles[other])
		if err != nil {
			return nil, err
		}
		config.Fallbacks = append(config.Fallbacks, untie.FontFace{Bytes: data})
	}
	config.Fallbacks = append(config.Fallbacks, extra...)
	set, err := untie.LoadFontSet(config)
	if err != nil {
		return nil, err
	}
	engine, err := untie.NewEngine(set, limits)
	if err != nil {
		return nil, err
	}
	return &loadedFonts{engine: engine, set: set}, nil
}
