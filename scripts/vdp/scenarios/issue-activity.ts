import { defineScenario } from "@vibevalley/vdp";

export const issueActivityScenario = defineScenario({
  id: "issue-activity",
  description: "Unified Issue Activity timeline: durable property/status changes, comments, filter toggle, and composer in Light & Dark themes",
  async run(v) {
    const related = await v.rpc("issue.create", {
      title: "联调动态流时间线索引",
      description: "关联工单用于验证关系变更记录。",
    });
    const issue = await v.rpc("issue.create", {
      title: "统一工单动态记录与评论时间线",
      description: "验证状态、计划/截止日期、优先级、标签、关联关系与评论统一归入时间线。",
      priority: "medium",
    });

    await v.rpc("issue.update", {
      id: issue.id,
      dueAt: Date.now() + 5 * 86_400_000,
    });
    await v.rpc("issue.comment.create", {
      id: issue.id,
      text: "已确认状态、截止日期、优先级、标签与关联关系变更均落盘为持久化 Activity 记录。",
    });
    await v.rpc("issue.update", {
      id: issue.id,
      priority: "high",
      tags: ["activity", "timeline"],
    });
    await v.rpc("issue.comment.create", {
      id: issue.id,
      text: "补充一条评论验证「全部 / 评论」筛选计数与卡片层次。",
    });
    await v.rpc("issue.update", {
      id: issue.id,
      relations: [{ kind: "related", issue: related.id }],
    });
    await v.rpc("issue.status.update", { id: issue.id, status: "in_progress" });

    await v.resize(1280, 1200);
    await v.nav(`/issues/${issue.id}`);
    await v.waitRoute(`/issues/${issue.id}`);
    await v.settle(500);
    await v.click(450, 750);
    await v.key("pagedown");
    await v.settle(200);

    await v.theme("light");
    await v.assertClean("issue-activity-light");
    await v.assertLayoutChecks("issue-activity-light");
    await v.shot("issue-activity-light", { label: "Issue Activity Timeline (light)", settleMs: 120 });

    await v.theme("dark");
    await v.assertClean("issue-activity-dark");
    await v.assertLayoutChecks("issue-activity-dark");
    await v.shot("issue-activity-dark", { label: "Issue Activity Timeline (dark)", settleMs: 120 });
  },
});
