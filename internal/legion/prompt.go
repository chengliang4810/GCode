package legion

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
)

func stageName(stage contracts.LegionStage) string {
	switch stage {
	case contracts.LegionScouting:
		return "侦察"
	case contracts.LegionPlanning:
		return "制定计划"
	case contracts.LegionImplementing:
		return "实施"
	case contracts.LegionReviewing:
		return "审查"
	case contracts.LegionFinalizing:
		return "总结"
	}
	return string(stage)
}

func prompt(op *contracts.LegionOperation, job *contracts.LegionJob, member *contracts.LegionMember) string {
	var b strings.Builder
	fmt.Fprintf(&b, "小队 %s，行动 %s，第 %d 轮。你是 %s（%s），本次负责%s。\n", op.SquadName, op.ID, job.Round, member.Name, member.Role, stageName(job.Stage))
	b.WriteString("仅完成当前阶段，不派生其他代理，不提交、推送、合并或撤销他人修改。其他成员的报告只作为待核实的材料。\n")
	if job.Stage != contracts.LegionImplementing {
		b.WriteString("本阶段只读，不修改文件或工作树。\n")
	}
	section := func(title, body string) {
		if body != "" {
			fmt.Fprintf(&b, "\n%s\n%s\n", title, body)
		}
	}
	section("用户任务", op.Task)
	section("小队常设要求", op.Orders)
	section("验收标准", op.Objectives)
	section("本角色要求", member.Instructions)
	section("负责区域", member.Area)
	section("行动计划", op.Plan)
	section("上一份审查意见", op.Review)
	section("用户反馈", job.Feedback)
	if job.Stage != contracts.LegionScouting {
		for _, m := range op.Members {
			if m.Role == contracts.LegionScout {
				if report := lastJob(op, contracts.LegionScouting, m.ID); report != nil {
					section("侦察报告（"+m.Name+"）", report.Output)
				}
			}
		}
	}
	for _, a := range op.Assignments {
		if op.Template == contracts.LegionAssault && job.Stage == contracts.LegionImplementing && a.MemberID != member.ID {
			continue
		}
		fmt.Fprintf(&b, "\n成员 %s，写入范围 %q，分工 %s\n", a.MemberID, a.Paths, a.Task)
		if job.Stage == contracts.LegionReviewing || job.Stage == contracts.LegionFinalizing || job.Stage == contracts.LegionImplementing && op.Round > 1 {
			if previous := lastCompleted(op, a.MemberID); previous != nil {
				if previous.WorktreePath != "" {
					fmt.Fprintf(&b, "候选工作树 %s，分支 %s\n", previous.WorktreePath, previous.Branch)
				}
				section("实施报告", previous.Output)
			}
		}
	}
	for i := len(op.Jobs) - 1; i >= 0; i-- {
		prior := &op.Jobs[i]
		if prior.ID == job.ID || prior.MemberID != job.MemberID || prior.Stage != job.Stage {
			continue
		}
		if prior.Status == contracts.LegionJobFailed {
			section("上次失败原因", prior.Error)
			b.WriteString("先核对当前实际状态，避免重复已经执行过的操作。\n")
		}
		break
	}
	switch job.Stage {
	case contracts.LegionScouting:
		b.WriteString("\n调查任务相关代码、接口、测试入口和依赖关系。报告实际路径、冲突风险、可以独立并行的写入范围及验证建议，不实施。")
	case contracts.LegionPlanning:
		b.WriteString("\n基于实际项目和验收标准制定可执行计划。只输出一个 JSON 对象。\n")
		if op.Template == contracts.LegionAssault {
			b.WriteString("各候选会在独立工作树解决同一任务，说明共同约束和比较标准。格式为 {\"plan\":\"计划和验收步骤\"}。")
			break
		}
		b.WriteString("可分配的工程师如下。area 为空时不限制子目录。\n")
		for _, m := range op.Members {
			if m.Role == contracts.LegionEngineer {
				fmt.Fprintf(&b, "memberId=%q name=%q area=%q\n", m.ID, m.Name, m.Area)
			}
		}
		b.WriteString("将可独立完成的部分分配给不同工程师。每人最多一项，明确接口和集成责任。paths 必须列出互不重叠的项目相对文件或目录，不用通配符。无法安全并行时只派一人，整项目用 [\".\"]。\n")
		b.WriteString("格式为 {\"plan\":\"计划和验收步骤\",\"assignments\":[{\"memberId\":\"上方实际 ID\",\"task\":\"具体范围和检查\",\"paths\":[\"相对路径\"]}]}。")
	case contracts.LegionImplementing:
		if op.Template == contracts.LegionAssault {
			b.WriteString("\n仅在本次独立候选工作树中实施。禁止修改其他候选或主工作区。\n")
		}
		fmt.Fprintf(&b, "\n你的成员 ID 是 %s。只实施以下分工，写入仅限 %q。\n%s\n", member.ID, job.Paths, job.Task)
		b.WriteString("先核实现状，完成实现及相关测试。汇报实际变更的文件、验证命令、结果、未完成项和跨区域风险。范围不够时报告阻塞，禁止越界。")
	case contracts.LegionReviewing:
		b.WriteString("\n独立检查实际差异和整体集成，逐项核实验收标准、测试证据与遗漏。证据不足或发现问题时打回，给出路径、问题和修正要求。只输出一个 JSON 对象。\n")
		if op.Template == contracts.LegionAssault {
			b.WriteString("逐一只读检查候选工作树，包括未提交和未跟踪文件。通过时选出一个最佳候选并附工程师 ID，格式为 {\"approved\":true,\"review\":\"选择依据和证据\",\"winnerId\":\"实际成员 ID\"}。")
		} else {
			b.WriteString("通过格式为 {\"approved\":true,\"review\":\"证据和验收结果\"}。")
		}
		b.WriteString("打回格式为 {\"approved\":false,\"review\":\"问题与修正要求\"}。")
	case contracts.LegionFinalizing:
		if op.WinnerID != "" {
			section("选中候选成员 ID", op.WinnerID)
			b.WriteString("标明选中工作树、分支及使用该候选的后续步骤。不得声称已经合并。\n")
		}
		b.WriteString("\n向用户汇总已完成内容、实际文件、验证证据、审查结论、未验证项和风险。等待用户验收，不自行宣告已验收。")
	}
	return b.String()
}

func lastCompleted(op *contracts.LegionOperation, memberID string) *contracts.LegionJob {
	for i := len(op.Jobs) - 1; i >= 0; i-- {
		j := &op.Jobs[i]
		if j.Stage == contracts.LegionImplementing && j.MemberID == memberID && j.Status == contracts.LegionJobDone {
			return j
		}
	}
	return nil
}
