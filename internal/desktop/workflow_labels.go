package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// workflowPhaseLabel 是阶段在界面上的名字：脚本写了名字就用它，没写就用
// 阶段在脚本里的序号。内部 id 不当作名字。
func workflowPhaseLabel(c *ui.Context, phase workflow.RunPhaseView) string {
	if name := strings.TrimSpace(phase.Name); name != "" {
		return name
	}
	return fmt.Sprintf(tr(c, "Phase %d"), phase.Index+1)
}

// workflowStationLabel 是时间线上一站的名字。留白没写标题时用所属阶段的
// 序号，让人知道它长在哪一段；连所属阶段都找不到时就说它是一处留白。
func workflowStationLabel(c *ui.Context, station workflow.TimelineStation) string {
	if name := strings.TrimSpace(station.Name); name != "" {
		return name
	}
	if station.PhaseOrdinal > 0 {
		return fmt.Sprintf(tr(c, "Phase %d"), station.PhaseOrdinal)
	}
	return tr(c, "Hole")
}

// workflowActorLabel 是实例的显示名：脚本写了名字就用它。没写名字的实例
// 一律叫「未命名智能体」，只有这次运行里存在两条以上匿名实例时才带上
// 运行内序号——单独一条的 1 没有任何区分对象，只是噪声。
func workflowActorLabel(c *ui.Context, order int, name string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	if order > 0 {
		return fmt.Sprintf(tr(c, "Unnamed agent %d"), order)
	}
	return tr(c, "Unnamed agent")
}

// workflowRunLabel 是一次运行在界面上的名字：没有名字时说它的状态。
func (a *App) workflowRunLabel(c *ui.Context, view workflow.RunView) string {
	if name := strings.TrimSpace(view.Name); name != "" {
		return name
	}
	return a.workflowRunKindWord(c, view)
}
