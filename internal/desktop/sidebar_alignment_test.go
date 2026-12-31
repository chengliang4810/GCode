package desktop

import (
	"fmt"
	"math"
	"testing"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestSidebarSharedLeftRail(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{900, 1320} {
			for _, font := range []float64{14, 20} {
				t.Run(fmt.Sprintf("dark-%v-width-%d-font-%g", dark, width, font), func(t *testing.T) {
					a := sidebarLayoutApp(t)
					if width == 900 {
						a.sidebarWidth = 264
					}
					a.state.Sessions[0].Pinned = true
					a.state.Settings.Appearance.FontSize = font
					a.state.Settings.Appearance.Mode = "light"
					if dark {
						a.state.Settings.Appearance.Mode = "dark"
					}
					tt := ui.NewTester(a.View, float32(width), 1400)
					defer tt.Close()
					tt.SetTitleBar(ui.TitleBar{Height: 44, Left: 68})
					tt.SetLocale(a.state.Settings.General.Language)
					if search, ok := tt.Find("搜索对话"); !ok || search.W <= 0 || search.X < 0 || search.X+search.W > a.sidebarWidth {
						t.Fatalf("conversation search action is missing or clipped: %+v", search)
					}
					s := design.Sidebar()
					expected := float32(22) - s.RowPaddingX - s.IconSize/2
					for _, label := range []string{"新建对话", "已置顶", "项目", "对话", "fnbot", "未归属项目的对话", "了解对话输出目录内容", "第二项目的对话"} {
						r, ok := tt.Find(label)
						if !ok {
							t.Fatalf("missing %s", label)
						}
						if math.Abs(float64(r.X-expected)) > 0.5 {
							t.Fatalf("%s left=%g want=%g", label, r.X, expected)
						}
					}
				})
			}
		}
	}
}

func TestSidebarPrimaryNavigationContentIsVerticallyCentered(t *testing.T) {
	for _, font := range []float64{14, 20} {
		t.Run(fmt.Sprintf("font-%g", font), func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.General.Language = "zh-CN"
			a.state.Settings.Appearance.FontSize = font
			tt := ui.NewTester(func() { a.sidebarNavigation() }, 350, 240)
			tt.SetLocale("zh-CN")
			for _, label := range []string{"新建对话", "看板", "军团", "自动化"} {
				row, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing navigation label %q", label)
				}
				image := tt.Image()
				inkTop, inkBottom := -1, -1
				left := int(row.X + design.Sidebar().RowPaddingX + design.Sidebar().IconSize + 8)
				for y := int(row.Y); y < int(row.Y+row.H); y++ {
					for x := left; x < int(row.X+row.W); x++ {
						pixel := image.RGBAAt(x, y)
						if int(pixel.R)+int(pixel.G)+int(pixel.B) < 450 {
							if inkTop < 0 {
								inkTop = y
							}
							inkBottom = y
							break
						}
					}
				}
				if inkTop < 0 || math.Abs(float64((inkTop+inkBottom+1)/2)-float64(row.Y+row.H/2)) > 1 {
					t.Fatalf("%q text ink is not vertically centered: row=%+v ink=%d..%d", label, row, inkTop, inkBottom)
				}
			}
		})
	}
}

func TestSidebarAnchorsMatchWorkspaceCardEdges(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 900, 880)
	newConversation, ok := tt.Find("New conversation")
	if !ok {
		t.Fatal("new conversation control is missing")
	}
	settings, ok := tt.Find("Settings")
	if !ok {
		t.Fatal("settings control is missing")
	}
	if newConversation.Y != titlebarBandHeight() {
		t.Fatalf("new conversation top=%g, want workspace card top=%g", newConversation.Y, titlebarBandHeight())
	}
	wantBottom := float32(880) - design.WorkspaceInset
	if settings.Y+settings.H != wantBottom {
		t.Fatalf("settings bottom=%g, want workspace card bottom=%g", settings.Y+settings.H, wantBottom)
	}
}
