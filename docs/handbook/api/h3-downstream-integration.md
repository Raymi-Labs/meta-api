# 元衡 MiniMax H3 视频任务联调手册

供从服务端调用元衡的业务系统使用。快速受理与业务单号查询从服务端 v1.56.0 提供。接入前先执行下面的免费探测，确认目标环境已经升级。

## 三个标识

| 标识 | 谁提供 | 怎么用 |
| --- | --- | --- |
| API Key | 元衡控制台 | 在服务端通过 `Authorization: Bearer ...` 发送。使用同一把有效的业务 Key 提交、找回、查询和下载。 |
| 业务单号 | 贵方系统 | 用户确认生成时创建，建议使用 UUID。先保存到数据库，再发起请求。同一次生成的所有重试使用同一个单号。 |
| 任务 ID | 元衡提交或找回接口 | 形如 `task_...`，用于查询进度和下载。网关请求 ID 供排障使用。 |

一把 API Key 可以关联多笔视频。查一笔任务需要 API Key 加**任务 ID**，或者 API Key 加**业务单号**。业务单号按令牌和付款身份隔离。请由贵方后端保存终端用户与业务单号的归属，并在向用户展示或下载成品前校验归属。

查询和下载沿用网关的 Key 鉴权。请保持业务 Key 已启用、未过期，调用来源满足 IP 限制。使用限额 Key 时请留有可用额度，额度耗尽可能导致只读请求也被拒绝。

## 先确认环境（免费）

以下示例使用 Bash。把有效的元衡业务密钥放入服务端环境变量 `META_API_KEY`，服务地址为 `https://meta-api.com`。

```bash
BASE=https://meta-api.com
curl -sS -i "$BASE/v1/video-submissions/probe-never-created-001" \
  -H "Authorization: Bearer $META_API_KEY"
```

用一个从未使用的单号探测，预期得到 HTTP 404 和 JSON 字段 `error.code = receipt_not_found`。HTML、其他 404 或 401 均不能证明环境已就绪。首次联调先通过此项再提交付费生成。

## 提交一笔任务（计费）

接口为 `POST /v1/videos/submissions`。支持经元衡原生 MiniMax 渠道提交的 H3 视频型号，正文使用 JSON。旧入口 `POST /v1/videos` 和已有任务号仍可使用。需要快速回执和按业务单号找回时，请把提交请求切到新入口。

下面是一次 5 秒、768P 的付费生成。请把生成的单号和实际发送的 JSON 原文字节一起持久化。业务单号允许 8–128 个 ASCII 字母、数字和以下字符 `._:-`。请求重试时复用相同的 Key、单号和正文，包括空格及换行。每次有意重新生成才分配新单号。

```bash
OPERATION_ID=$(uuidgen)
cat > video-request.json <<'JSON'
{"model":"MiniMax-H3","prompt":"日落时分的海岸，镜头缓慢向前。","duration":5,"resolution":"768P","ratio":"16:9"}
JSON

curl -sS -i -X POST "$BASE/v1/videos/submissions" \
  -H "Authorization: Bearer $META_API_KEY" \
  -H "Idempotency-Key: $OPERATION_ID" \
  -H 'Content-Type: application/json' \
  --data-binary @video-request.json
```

首次成功受理返回 HTTP 200。响应示例如下，实际任务号由服务端生成。

```json
{"id":"task_EXAMPLE","task_id":"task_EXAMPLE","object":"video","model":"MiniMax-H3","status":"queued","progress":0,"created_at":1796270000}
```

保存 `id` 后即可向用户展示“已受理”。回执表示任务已保存且通过额度检查，成品稍后获取。受理耗时包含贵方上传参考素材的时间。需要图生视频时，在 JSON 的 `content` 中提供文本和有权使用的图片，如下所示。替换图片地址并保留外层模型、时长、分辨率及比例字段。

```json
{
  "model":"MiniMax-H3",
  "duration":5,
  "resolution":"768P",
  "ratio":"16:9",
  "content":[
    {"type":"text","text":"保留参考图构图，镜头缓慢推进。"},
    {"type":"image_url","image_url":{"url":"https://assets.example.com/reference.png"},"role":"reference_image"}
  ]
}
```

## 超时或回执丢失

先按原业务单号执行只读查询，即使没有拿到任务 ID 也能调用。

```bash
curl -sS -i "$BASE/v1/video-submissions/$OPERATION_ID" \
  -H "Authorization: Bearer $META_API_KEY"
```

| 服务响应 | 贵方系统的处理 |
| --- | --- |
| 200，包含 `id` | 绑定原业务单号和任务 ID，继续查任务。 |
| 409，`submission_preparing` | 首次受理仍在进行。按 `Retry-After` 延迟，再查原单号。 |
| 404，`receipt_not_found` | 确认环境、API Key 和单号正确。可用同一单号、同一 JSON 重试新提交接口。并发到达也只允许一个请求受理。历史旧入口创建的任务用原任务 ID 查询。 |
| 409，`idempotency_conflict` | 同单号对应的 JSON 已改变。查原单号找回任务，检查本地保存的请求正文。 |
| `submission_reconciling`，或状态为 `unknown` | 显示“平台核对中”，保留原单号。持续无进展时，将业务单号、任务 ID 和发起时间提供给客服。 |
| 401 / 403 | 检查服务端 Key、访问来源、分组、模型权限，以及返回的额度提示。 |
| 429 / 5xx / 网络中断 | 保留原单号，退避后先查回执。业务超时可以结束前端等待，后台继续查询。 |

请将“用户刷新页面”“消息队列重复投递”“后台重启”都关联到原业务单号。对付费 POST 使用新单号会创建独立任务。

## 轮询状态和下载

```bash
TASK_ID=task_EXAMPLE  # 替换为真实回执的 id
curl -fsS "$BASE/v1/videos/$TASK_ID" \
  -H "Authorization: Bearer $META_API_KEY"
```

建议首次间隔 3 秒，之后增加到 10–15 秒并加少量随机延迟。`queued` 展示“已受理”，`in_progress` 展示“生成中”，`completed` 才开始下载，`failed` 读取 `error` 并展示失败原因。`unknown` 保留原任务等待核对。由服务端持续轮询，用户关闭页面后再次进入时读取已保存的状态。

```bash
curl --fail --show-error --silent \
  -H "Authorization: Bearer $META_API_KEY" \
  -D video-headers.txt -o result.mp4.part "$BASE/v1/videos/$TASK_ID/content" &&
  mv result.mp4.part result.mp4
```

下载响应为视频二进制。业务代码应检查 HTTP 状态及视频内容类型，再将成品写入贵方存储。下载中断可重新执行 GET。查询与下载已有任务不会触发新的付费生成。

## 联调验收

1. 用有效 Key 对未使用的业务单号执行免费探测，取得预期 JSON。
2. 提交一笔已获授权的测试生成，记录业务单号、任务 ID 和回执耗时。前端应在生成完成前显示“已受理”。
3. 模拟丢弃该回执，按原单号查询，核对找回同一任务 ID。再用同一单号和相同正文重试，核对仍只有一个任务、一笔生成费用。
4. 同一单号更改提示词，期望 409。换另一把 Key 按原业务单号查询，期望 `receipt_not_found`。
5. 等待任务完成，用 GET 下载并播放视频。刷新贵方页面后仍能找到同一个成品。
