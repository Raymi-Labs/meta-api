# Agent Note: 管理表单分区与 Markdown 按内容加载

Status: implemented

## Problem

渠道和标签表单分别用大型组件维护回填、分区展开、特殊厂商字段、提示文案及提交转换。渠道响应头等待还新增了必须原样保留未知 setting 的持久化契约。管理员用户、模型、兑换码与订阅抽屉各自定义卡片、标题图标和固定白色页脚；模型与兑换码表单另有请求代次、加载成功和完整快照约束。Markdown 首屏的代码语法高亮、数学公式、图表及 Mermaid 依赖跨越多个共享 AST 模块，手工分包可能把 KaTeX 或 Mermaid 再次引回初始页面。

## Decision

渠道与标签沿 5A 的职责边界拆成基本信息、API、模型、分组、配额、高级和额外设置组件。拆分仍在原编辑器中操作同一草稿，由原处理器回填、转换和提交，不引入第二份状态或新接口。可选区保留原生 `<details>`，以键盘可操作的 summary 汇总当前配置。摘要严格遵循子组件字段归属：模型映射只统计 `model_mapping`，参数/请求头覆写和状态码映射归入高级设置；客户端限制与启用的上游容量归入额外设置。标签配额摘要优先使用实时表单值；禁用且两种限额为零的历史策略视为未配置，保持折叠；摘要经 `t` 翻译，并为 17 种语言同步计数文案。标签共享池右侧仅显示配置状态，避免重复分区标题；640px 及以下，带长说明的摘要改为整行排列标题与说明、状态另起一行。卡片区块头和 summary 统一横向对齐，抽屉窄屏页脚把上下导航箭头收在一个不可拆分的组中。

五个管理员抽屉复用 `adminDrawer.css`：token 背景的扁平边框卡片、浅填充方形图标、二级文字颜色和透明页脚。每个表单仍持有自己的请求、权限和提交流程。模型与兑换码继续使用独立详情请求代次、保存防重入、失败门槛、完整 `initValues` 快照、最新 refresh 引用和创建下载确认；没有把它们抽象成共同状态控制器。

Markdown 在解析前先识别并遮蔽围栏代码与行内代码，再预处理美元与括号分隔符。单美元扫描先检查同行闭合公式，完整校验后才尝试识别价格；公式首尾空白、未闭合的括号、中文句读及常见英文自然语言会让候选不成立。失败的美元对不消费后续字符，因此单价或价格范围后接公式仍能完整扫描；仅当正文中另有公式时才转义已识别的货币 `$`。普通价格不触发数学组件，普通正文通过 `remark-gfm`、换行及高亮照常渲染。发现真实表达式后，一次并行动态加载 `remark-math`、`rehype-katex` 和 KaTeX 样式，并缓存两个插件；图表首次渲染时动态导入 Mermaid 单例并初始化。等待导入期间先显示原始表达式/图表代码。异步完成检查组件的取消标记，Mermaid 每次渲染使用新节点，以免旧渲染覆盖当前内容。

[单美元公式与价格判别](../bug-fix/2026-12-05-markdown-inline-dollars.md)补充单 `$` 完整候选扫描及货币范围边界。

Rollup 继续把 React、Semi、Highlight 和 GFM 放进通用分包，但不把 Mermaid 或数学适配器强制命名为 `manualChunks`。这使共享解析/AST 代码可以留在 Markdown 通用 chunk，KaTeX/公式适配器和 Mermaid 保持动态入口。产物验证逐条读取 `MarkdownRenderer`、`markdown` 文件的静态 import，并用生产页面拦截网络请求确认普通内容不下载重型模块。

## Existing capability review

- [控制台表单视图](2026-12-04-console-form-views.md)定义列表数据、表单视图和异步状态的职责边界；本次使用于渠道/标签分区，未改动上游数据与接口。
- [模型与兑换码会话隔离](../bug-fix/2026-10-24-admin-edit-session-isolation.md)是模型和兑换码编辑生命周期的既有真值；新增的视觉皮肤不更改详情请求、完整快照、重开身份、错误处理或提交锁。旧浏览器脚本的请求/载荷断言曾假定未变字段必须出现在 PUT；现已改为同时核验界面完整回填和只写用户改动字段。
- [流式渠道响应头等待](../feature/2026-11-16-channel-stream-header-timeout.md)与[模型目录发现](../bug-fix/2026-11-16-channel-model-discovery.md)的行为和隔离边界继续保留；更新后的实际表单浏览器回归均通过。
- [官方模型资料所有权](../feature/2026-10-31-model-official-defaults.md)要求未改元数据不得被浏览器表单值改写成手动所有权，因此保留完整初始快照用于对比，只提交真正变化的元数据。会话浏览器断言与此契约一致。
- 旧 5B 工作树没有合并；管理员抽屉来自当前起点的原始组件。

## Alternatives considered

- 把所有抽屉改成共同表单控制器可以减少重复，不过创建用户、兑换码下载提示、订阅购买字段和模型厂商更新具有不同状态边界；只共用样式可以稳定统一视觉同时不迁移这些契约。
- 静态加载 KaTeX/Mermaid 或在挂载组件时加载整个 Markdown 包更容易实现，但每个普通帮助文档或聊天消息都会承担重型下载。只有可见公式/图表才加载对应引擎，允许文本先显示并在异步结束后排版。
- 只删除 `remark-math`/`rehype-katex` 的 manual chunk 看似足够，但曾由生产 Rollup 产物证明 `MarkdownRenderer` 静态导入 markdown chunk，后者又静态导入 KaTeX。把 parser 和 renderer 一起作为公式延迟图，并让共享 AST 由 Rollup 自动归组，实际静态依赖检查通过。
- 为轻量 smoke test 创建独立入口有更短反馈周期，但它缺少应用正式构建中的代码分包、预加载链和文档路由。最终浏览器测试直接运行 `web/dist` 并通过公开协议文档页注入合成内容。

## Verification

- `bun test web/src/components/table/channels/modals/channelFormUtils.test.js web/src/components/table/channels/modals/channelEditorHelpers.test.js web/src/components/common/markdown/markdownMath.test.js`：101 项通过，148 次断言；覆盖数字小数公式、算符、同段多式、货币与公式相邻、自然语言假阳性、字段归属隔离和标签摘要。
- `node web/scripts/channel-editor-wave5.browser.mjs`：Chrome/158，12 张 1440×900/390×844、亮/暗截图，0 页面/控制台错误；验证历史标签禁用零限额保持折叠，启用和录入金额后摘要实时更新；390px 标签配额标题只出现一次、状态不再重复标题且说明占满行宽、状态位于说明下方。
- `node web/scripts/channel-stream-timeout.browser.mjs` 与 `node web/scripts/channel-model-discovery.browser.mjs`：本次均通过真实 Chrome。
- 不传环境变量运行 `node web/scripts/admin-drawers-wave5.browser.mjs`：退出码 0；Chrome/158 的 20 个布局场景与 5 张自有抽屉截图通过，0 页面错误；可选会话隔离子套件因本机未安装/解析到 Playwright 而跳过，未依赖用户级缓存路径。
- `node web/scripts/admin-edit-session.browser.mjs`：模型/兑换码 20 个会话回归通过，覆盖 A→B、同 ID 重开、加载失败、快照、失败保留、重复提交、旧保存刷新、下载提示与登录过期；不把无变化模型元数据加入 PATCH。
- `node web/scripts/model-performance.browser.mjs` 与 `node web/scripts/model-description.browser.mjs`：既有实际 UI 契约通过。
- `cd web && PUPPETEER_EXECUTABLE_PATH=... bun run build`：语言资源 36/36、Image Playground 子项目和 Vite 构建成功，重新生成 MarkdownRenderer 生产分包；生产预渲染 Chrome 完成登录、注册、价格、下载及关于页面。
- `node web/scripts/markdown-lazy-chunks.browser.mjs`：Chrome/158 直接加载 `web/dist`。桌面暗色与手机亮色入口在普通 Markdown 的 KaTeX/Mermaid JS/CSS 请求数均为 0；追加含小数开头公式、货币价格、范围公式、显示公式和 Mermaid 图的正文后按需各请求 KaTeX JS、KaTeX CSS、Mermaid core 各 1 次，DOM 注解核对公式内容并保留 `$19.99` 文本，控制台/页面错误 0。产物 `MarkdownRenderer-CW-_intt.js` 12887 bytes/5054 gzip、`markdown-CdFJsN9d.js` 334173/100902 gzip；两者静态 import 不包含 KaTeX 或 Mermaid；KaTeX JS 265636/77367 gzip，CSS 28790/8016 gzip，Mermaid core 432158/117504 gzip。顶层 `dist/index.html` 没有引用任何重型资源。另验收的独立生产夹具发现并修复了 `remark-math → micromark-extension-math → katex` 静态回引，故最终判断基于应用真实产物，不基于夹具的 chunk 图。
- 最终全量生产 build 执行退出码 0，语言资源检查通过。`make verify-notes` 通过（371 篇笔记及链接/封存校验）；本次 JavaScript/JSX 定向 ESLint、改动代码和记录的 Prettier 检查、`git diff --check` 均通过。全仓 `bun run eslint` 因仓库既有缺失文件头、生成的 `web/dist` 文件等报告 3864 个错误；全仓 `bun run lint` 扫描既有 `docs-dist`、Image Playground 和其他文件，报告 3983 个格式问题，均不属于本次改动。已清理构建生成的 `outputs/` 与 `web/public/image-playground/* 2.*` 副本。遵循阶段范围，仅创建本地提交，未 push、打 tag 或发布。

## Consequences

首次出现公式时插件异步加载期间表达式原文可见，插件载入后由 React 重绘公式；完成后实例级缓存避免后续同一页面组件再次发起请求。普通正文只保留小型检测器，并以 RWD 页面浏览器网络记录验证没有重型请求。手写 dollar 判别对完整同行候选做检查，避免金额正则的小数回溯误认数字公式，也避免半截转义公式；括号、中文句读、普通英文连接词和自然语言候选被拒后，后续美元可继续成为公式起始符。金额仅消费数值及紧邻单位，公式、显式分隔符和不完整 Markdown 均无新的存储格式。

图标仅是表单分区的装饰层；5 个管理员抽屉保留各自接口、用户权限和提交语义。组件结构、状态错误和数据字段仍由原入口维护，样式在共享文件统一。摘要字段需和职责组件同步维护，因此测试为各分区建立互斥断言。Chrome 20 种布局场景覆盖 5 抽屉、1440/390 像素和明/暗配色；独立会话测试仍作为模型/兑换码交互契约的完整回归依据。
