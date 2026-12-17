---
name: Gitage
status: final
updated: 2026-12-17
sources:
  - _bmad-output/planning-artifacts/requirements-spec.md
  - _bmad-output/planning-artifacts/architecture/architecture-gitage-2026-12-17/ARCHITECTURE-SPINE.md
  - _bmad-output/planning-artifacts/design/frontend-design.md
colors:
  background: "#FAFAF8"
  surface: "#FFFFFF"
  surfaceMuted: "#F4F4F1"
  text: "#18181B"
  textMuted: "#52525B"
  textFaint: "#71717A"
  border: "#E4E4E0"
  borderStrong: "#D4D4CE"
  primary: "#1F4E4A"
  primaryHover: "#173C39"
  primarySoft: "#E7F0EE"
  accentUpdate24h: "#B45309"
  accentUpdate24hSoft: "#FEF3E2"
  accentUpdate7d: "#1D4ED8"
  accentUpdate7dSoft: "#EAF0FE"
  danger: "#B91C1C"
  dangerSoft: "#FEEBEB"
  success: "#15803D"
  successSoft: "#E8F5EC"
  codeBackground: "#F4F4F1"
typography:
  body:
    fontFamily: 'system-ui, "IBM Plex Sans", "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    fontSize: 14px
    lineHeight: 1.65
  heading:
    fontFamily: 'system-ui, "IBM Plex Sans", "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif'
    fontWeight: 600
  mono:
    fontFamily: 'ui-monospace, "JetBrains Mono", "Cascadia Code", Consolas, monospace'
    fontSize: 13px
rounded:
  sm: 2px
  md: 4px
  lg: 6px
spacing:
  xs: 4px
  sm: 8px
  md: 12px
  lg: 16px
  xl: 24px
  xxl: 32px
components:
  button:
    radius: "{rounded.md}"
    height: 32px
    primaryBackground: "{colors.primary}"
    primaryText: "#FFFFFF"
  input:
    radius: "{rounded.md}"
    height: 32px
    border: "{colors.borderStrong}"
  table:
    rowHeight: 40px
    headerBackground: "{colors.surfaceMuted}"
    border: "{colors.border}"
  card:
    radius: "{rounded.md}"
    border: "{colors.border}"
    background: "{colors.surface}"
  badgeUpdate24h:
    background: "{colors.accentUpdate24hSoft}"
    text: "{colors.accentUpdate24h}"
  badgeUpdate7d:
    background: "{colors.accentUpdate7dSoft}"
    text: "{colors.accentUpdate7d}"
---

# Gitage 视觉规范（DESIGN.md）

## Brand & Style
Gitage 是内网开发团队每天使用的 Git 静态站点与文档服务：既读文档，也做管理。视觉基调是**克制的编辑式工具风格**（editorial utility）：像一份排印清楚的工程手册与工具台，信息优先，装饰退后。不使用营销式大标题、渐变、玻璃拟态或大型圆角卡片；不把界面做成“AI 生成模板”。

风格来源：`ui-ux-pro-max`（editorial minimal / developer docs，JetBrains Mono + IBM Plex Sans 气质；因离线不加载 Google Fonts，改用系统字体栈回退）；`taste-skill`（开发者工具用锐利/小圆角，不用紫色或渐变，不用 emoji，不滚动淡入，不写空洞口号）。

## Colors
- 纸白底 `{colors.background}` + 白色内容面 `{colors.surface}`，中心内容区最大宽度 1200px（文档页 1320px）。
- 文字：主 `{colors.text}`，次 `{colors.textMuted}`，弱 `{colors.textFaint}`（仅用于辅助信息，不小于 12px）。
- 主强调 `{colors.primary}`（深青，非蓝紫）：主按钮、当前导航、链接、焦点环。悬停 `{colors.primaryHover}`，浅底 `{colors.primarySoft}`。
- 更新状态：24 小时内 `{colors.accentUpdate24h}` + 浅底并带文字「24h 内」；7 天内 `{colors.accentUpdate7d}` + 浅底「7 天内」；超过 7 天无徽标。颜色不是唯一信号，必须同时出现文字/圆点说明。
- 语义色：危险、成功仅用于状态与提示，不铺大面积背景。
- Element Plus 主题变量覆盖：`--el-color-primary: #1F4E4A`，圆角 `4px`，字体继承。

## Typography
- 正文 14px/1.65；页面标题 24px/600；区块标题 18px/600；表格 13.5px；辅助 12–13px。
- 等宽 `{typography.mono}` 用于代码、路径、分支名、commit hash、时间戳。
- Markdown 内容：16px/1.7，行宽 ≤ 78ch；`h1` 28px，`h2` 22px 带下边框，`h3` 18px；代码块 13px + 浅灰底；表头浅灰底；链接深青带下划线，悬停加深；引用块左侧 2px 边框。
- 不使用全大写英文标语或超大展示字。

## Layout & Spacing
- 4px 基准栅格：`{spacing.xs}`–`{spacing.xxl}`。页面外边距桌面 24px，移动 16px。
- 公开页顶部导航高 52px：左侧字标「Gitage」（墨色，等宽粗体字标，非图形 logo），中部导航（首页、项目、关于），右侧「管理」链接（边框按钮样式）。
- 文档页（≥1200px）：左目录 260px | 内容自适应 | 右 TOC 200px；目录滚动吸附；移动端目录抽屉。
- 目录浏览页：元信息行（面包屑 + 分支 + 部署状态）→ 工具条（排序/筛选/视图切换）→ 表格。
- 管理页：左侧 220px 分组导航 + 主内容；主内容区顶部页面标题 + 操作按钮；表格与表单保持同一左对齐线。

## Elevation & Depth
- 默认无阴影；仅浮层（下拉、对话框、抽屉）使用轻阴影 `0 8px 24px rgba(24,24,27,0.12)`；边框 1px 分层。
- 不使用发光、模糊玻璃、渐变遮罩。

## Shapes
- 圆角仅 `{rounded.sm}`–`{rounded.lg}`；按钮/输入 `{rounded.md}`，标签/徽标 `{rounded.sm}`，对话框 `{rounded.lg}`。禁止 12px 以上大圆角卡片与胶囊按钮（状态标签除外）。

## Components
- **顶部导航**：白底 1px 底边框；当前项深青文字 + 2px 下划线。
- **按钮**：主按钮深青底白字；次按钮白底边框；危险按钮红字白底红边；文字链接按钮。高度 32px，紧凑表格操作高度 28px。
- **表格**：表头浅灰底 12.5px 中等字重；行高 40px；悬停浅底；无斑马纹；空态显示 EmptyState。
- **标签/徽标**：更新徽标按颜色 token 并含文字；状态徽标（queued/running/success/failed）使用文字 + 小圆点。
- **表单**：label 在输入上方（管理表单），必填 `*`；错误信息在字段下方；对话框宽度 480–560px；聚焦环 2px 深青。
- **目录树**：缩进 12px/层；当前文件浅青底 + 左侧 2px 竖线；目录可折叠；节点右侧可显示小更新点。
- **文件预览**：预览区白底边框；顶部工具条（文件名、路径、下载、在新窗口打开）；kkFileView iframe 高度 `min(80vh, 860px)`。
- **代码块**：浅灰底，等宽，横向滚动，复制按钮右上。
- **图标**：统一线性 SVG（20/24 viewBox，stroke 1.75），不用 emoji。

## Do's and Don'ts
- Do：信息密度高、对齐线一致、用文字标签表达更新状态、等宽显示路径与分支、错误可恢复。
- Do：移动端 375px 无横向滚动，表格可横向滚动，导航折叠为菜单。
- Don't：渐变、紫色/薰衣草、emoji、营销口号、超大 hero、大圆角卡片堆叠、滚动淡入、无意义插图。
- Don't：仅用颜色表达状态；不使用在线字体/CDN 资源。
