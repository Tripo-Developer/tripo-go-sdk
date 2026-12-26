# tripo3d-sdk（Go 版）

[English](./README.md) · **简体中文**

Tripo 官方 **Go SDK**，用于访问 [Tripo3D v3 API](https://developers.tripo3d.com/zh/docs/introduction) —— 覆盖 AI 3D 生成的完整能力：文生 3D、图生 3D、多视角生 3D、重贴图、网格编辑、自动绑骨与动画重定向。

- **零第三方依赖** —— 完全基于 `net/http` 与标准库构建。
- 所有方法都接受 `context.Context`，天然支持取消与超时。
- 对瞬态网络错误 / 5xx 自动重试，支持 `Retry-After`。
- 强类型的错误值（`*APIError`、`*ChatError`、`*TaskError`、`*TimeoutError`、`*RequestError`），可配合 `errors.As` 使用。
- `WaitForTask` 轮询器，支持进度回调。
- 与 [`tripo3d-sdk-js`](../tripo3d-sdk-js)、[`tripo3d-sdk-rust`](../tripo3d-sdk-rust) 是同源姊妹 SDK —— API 能力一致，各自遵循语言惯例。

> 国内 Base URL：`https://openapi.tripo3d.com/v3`  
> 海外 Base URL：`https://openapi.tripo3d.ai/v3`  
> 本 SDK 面向 **v3** REST 接口，**不是**旧的 `/v2/openapi/task` 接口。  
> 可通过 `BaseURL` 选择区域（见[客户端参数](#客户端参数)）。

---

## 安装

```bash
go get github.com/Tripo-Developer/tripo-go-sdk
```

0.4.x 及更早的版本以 `github.com/VAST-AI-Research/tripo-go-sdk` 发布。升级时，请把代码和 `go.mod` 里的这个导入路径换成 `github.com/Tripo-Developer/tripo-go-sdk`。

如果是基于本地代码进行开发调试，可以改用 `replace` 指令：

```bash
go mod edit -replace github.com/Tripo-Developer/tripo-go-sdk=../tripo3d-sdk-go
go mod tidy
```

先在 [Tripo 控制台](https://platform.tripo3d.com/) 创建 API Key 并导出（海外请使用 [platform.tripo3d.ai](https://platform.tripo3d.ai/)）：

```bash
export TRIPO_API_KEY="tsk_..."
```

## 快速开始

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	tripo3d "github.com/Tripo-Developer/tripo-go-sdk"
)

func main() {
	client, err := tripo3d.NewClient(tripo3d.ClientOptions{}) // 默认读取 TRIPO_API_KEY
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()
	taskID, err := client.TextToModel(ctx, tripo3d.TextToModelParams{
		Prompt:         "一只可爱的红熊猫，抱着一根竹子",
		Model:          tripo3d.String(tripo3d.ModelVersionH31),
		Texture:        tripo3d.Bool(true),
		PBR:            tripo3d.Bool(true),
		TextureQuality: tripo3d.String("detailed"),
	})
	if err != nil {
		log.Fatal(err)
	}

	task, err := client.WaitForTask(ctx, taskID, tripo3d.WaitOptions{
		PollInterval: 2 * time.Second,
		OnProgress: func(t *tripo3d.Task) {
			fmt.Printf("%s — %d%%\n", t.Status, t.Progress)
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("模型下载地址：", task.PrimaryModelURL())
}
```

> ⚠️ 下载链接有效期很短，过期后重新查询任务即可刷新；文件本身会在创建约 **7 天后被删除**（以 `files_expire_at` 为准），请及时下载备份。可用 `client.DownloadModel(ctx, task)`。

---

## 客户端参数

```go
tripo3d.NewClient(tripo3d.ClientOptions{
	APIKey:     "",           // 默认读取 TRIPO_API_KEY 环境变量
	BaseURL:    "",           // 国内：https://openapi.tripo3d.com/v3 · 海外：https://openapi.tripo3d.ai/v3
	HTTPClient: nil,          // 默认：&http.Client{}
	Timeout:    0,            // 单次请求超时，默认 60 秒
	Retries:    0,            // 5xx / 网络错误的额外重试次数；0 = 默认值(2)，-1 = 禁用重试
	UserAgent:  "",
})
```

---

## API 一览

所有生成类方法都返回一个 `task_id`（`string`），随后可以用 `WaitForTask` 等待任务终态结果。

### 3D 生成

| 方法 | 端点 | 说明 |
| --- | --- | --- |
| `TextToModel(ctx, params)` | `POST /generation/text-to-model` | 文本 → 3D 模型 |
| `ImageToModel(ctx, params)` | `POST /generation/image-to-model` | 单图 → 3D 模型 |
| `MultiviewToModel(ctx, params)` | `POST /generation/multiview-to-model` | 2–4 个视角（用 `Views` 按角度指定，或按 `[front, left, back, right]` 顺序）→ 3D 模型 |
| `TextToImage(ctx, params)` | `POST /generation/text-to-image` | 文生概念图 |
| `ImageToImage(ctx, params)` | `POST /generation/image-to-image` | 图片风格转换 / 编辑 |
| `ImageToMultiview(ctx, params)` | `POST /generation/image-to-multiview` | 单图 → 4 视角图集 |
| `EditMultiview(ctx, params)` | `POST /generation/edit-multiview` | 编辑已生成的多视角图集 |
| `ImageToSplat(ctx, params)` | `POST /generation/image-to-splat` | 单图 → 3D 高斯泼溅（`.splat`） |
| `ImageToDepth(ctx, params)` | `POST /generation/image-to-depth` | 单图 → 深度图；结果在 `Output.DepthImageURL` |

### 模型后处理

| 方法 | 端点 | 说明 |
| --- | --- | --- |
| `TextureModel(ctx, params)` | `POST /models/texture` | 为已有模型重新贴图，用 `TexturePrompt` 描述要求 |
| `ConvertModel(ctx, params)` | `POST /models/convert` | 转换为 GLTF / FBX / OBJ / STL / USDZ / 3MF |
| `ImportModel(ctx, params)` | `POST /models/import` | 导入外部 GLB / GLTF / FBX / OBJ / STL，供后处理接口使用（免费） |
| `SegmentMesh(ctx, params)` | `POST /mesh/segment` | 语义分割 |
| `SmartSegment(ctx, params)` | `POST /mesh/smartsegment` | 从图片（`SegTypeImage`）或 GLB（`SegTypeModel`，须传 `Transform`）一键分割；结果在 `Output.SegModelURL` |
| `CompleteMesh(ctx, params)` | `POST /mesh/complete` | 网格补全 / 修复 |
| `DecimateMesh(ctx, params)` | `POST /mesh/decimate` | 减面 / 重拓扑 |
| `MeshUV(ctx, params)` | `POST /mesh/uv` | 重新展 UV，并映射原有贴图 / 骨骼 / 动画；额外返回 UV 布局预览图 |
| `PrintAutofix(ctx, params)` | `POST /mesh/print-autofix` | 检查可打印性（免费），可选自动修复（产出新模型时收 10 积分）；检查结果在 `Output.Printable` |
| `CreateSegmentMaskSession(ctx, params)` | `POST /mesh/segment-mask/sessions` | 建立会话，用对话为图片画分割 Mask；见[对话式分割 Mask](#对话式分割-mask) |
| `SendSegmentMaskMessage(ctx, sessionID, content, opts)` | `POST /mesh/segment-mask/sessions/{session_id}/messages` | 发送一条指令，返回文字回复或新一版 Mask |
| `GetSegmentMaskSession(ctx, sessionID)` | `GET /mesh/segment-mask/sessions/{session_id}` | 查询会话及其全部 Mask 和对话记录 |
| `FinishSegmentMaskSession(ctx, sessionID, maskVersion)` | `POST /mesh/segment-mask/sessions/{session_id}/finish` | 选定 Mask 版本，结束会话并结算积分 |

### 动画

| 方法 | 端点 | 说明 |
| --- | --- | --- |
| `RigCheck(ctx, params)` | `POST /animations/rig-check` | 检查模型是否可绑骨、推荐骨骼类型 |
| `RigModel(ctx, params)` | `POST /animations/rig` | 自动绑骨（未设置 `Model` 时发送 `RigModelV30`） |
| `RetargetAnimation(ctx, params)` | `POST /animations/retarget` | 应用预设动画 |

### 对话

| 方法 | 端点 | 说明 |
| --- | --- | --- |
| `CreateChatCompletion(ctx, params)` | `POST /openai/chat/completions` | 与大语言模型对话；见[与大语言模型对话](#与大语言模型对话) |
| `StreamChatCompletion(ctx, params, onChunk)` | `POST /openai/chat/completions` | 同上，流式输出，最后返回拼好的完整回复 |
| `ListChatModels(ctx)` | `GET /openai/models` | 列出可用的大语言模型 |

### 工具

| 方法 | 端点 | 说明 |
| --- | --- | --- |
| `GetTask(ctx, taskID)` | `GET /tasks/{task_id}` | 查询单个任务 |
| `ListTasks(ctx, taskIDs)` | `POST /tasks/list` | 批量查询最多 100 个任务；返回以 task_id 为键的 `Tasks` 和查不到的 `Missed` |
| `WaitForTask(ctx, taskID, opts)` | — | 轮询直到任务进入终态 |
| `UploadFile(ctx, data, filename, contentType)` | `POST /files` | 上传文件，返回 `file_token` |
| `UploadLargeFile(ctx, body, size, format)` | `POST /files/presign` + PUT | 把文件直接流式上传到存储；超过 60 MB 时推荐使用 |
| `PresignUpload(ctx, format)` | `POST /files/presign` | 预留 `file_token` 和用于 PUT 的存储地址 |
| `GetBalance(ctx)` | `GET /account/balance` | 查询账户余额 |
| `GetUsage(ctx, opts)` | `GET /account/usage` | 按任务列出积分消耗，最新的在前（`Limit` 最大 200，可用 `Offset` 翻页） |
| `GetUsageHistory(ctx, opts)` | `GET /account/usage/history` | 查询最长 31 天内每个任务的用量，含金额和标签，游标翻页 |
| `DownloadModel(ctx, task)` | — | 把任务的主模型 URL 下载为 `[]byte` |
| `VerifyWebhook(payload, header, secret, opts)` | — | 校验并解析一次 webhook 推送 |

---

## 传入图片 / 文件

所有接收图片或模型的接口都通过 `FileDescriptor` 类型的 `Input` 字段传入。用 `tripo3d.File(...)` 构建，具体是哪种引用由服务端自动推断 —— 公开 URL、`file_token`，或是需要复用其产物的上游任务 `task_id`：

```go
tripo3d.File("https://example.com/hero.png") // 公开 URL
tripo3d.File("8f2a4c...")                    // UploadFile 返回的 file_token
tripo3d.File(previousTaskID)                 // 复用上游任务的产物
```

如果不想依赖推断，也可以用显式构造函数：

```go
tripo3d.FileURL("https://example.com/hero.png")
tripo3d.FileToken("8f2a4c...")
tripo3d.FileDescriptor{Object: &tripo3d.ObjectRef{Bucket: "tripo-data", Key: "uploads/abc.png"}}
```

上传本地文件获取 `file_token`：

```go
data, _ := os.ReadFile("./hero.png")
uploaded, err := client.UploadFile(ctx, data, "hero.png", "image/png")

taskID, err := client.ImageToModel(ctx, tripo3d.ImageToModelParams{
	Input: tripo3d.File(uploaded.FileToken),
})
```

任务串联无需下载再上传，直接把上游 `task_id` 传进去即可：

```go
imageID, _ := client.TextToImage(ctx, tripo3d.TextToImageParams{
	Prompt: "一个低面数木质藏宝箱",
	Model:  tripo3d.String(tripo3d.ImageModelSeedreamV5),
})
client.WaitForTask(ctx, imageID, tripo3d.WaitOptions{})

modelID, _ := client.ImageToModel(ctx, tripo3d.ImageToModelParams{
	Input: tripo3d.File(imageID),
	Model: tripo3d.String(tripo3d.ModelVersionP2),
})
```

### 可选字段与指针辅助函数

可选的标量字段都是指针类型（这样 SDK 才能区分"未设置"与"零值"）。用 `tripo3d.Bool`、`tripo3d.String`、`tripo3d.Int64`、`tripo3d.Float64` 辅助函数来填充它们：

```go
tripo3d.TextToModelParams{
	Prompt:  "a cat",
	Texture: tripo3d.Bool(true),
	Model:   tripo3d.String(tripo3d.ModelVersionH31),
}
```

每个 `*Params` 结构体都有一个 `Extra map[string]interface{}` 字段，用于透传 SDK 尚未建模的新字段。

### 大文件与外部模型

`UploadFile` 会让文件经过 API 服务器中转。超过 60 MB 的文件请用 `UploadLargeFile`，它把文件直接流式传到存储。存储需要预先知道确切大小，所以要同时传入 reader 和文件大小。之后用 `ImportModel` 把外部模型变成一个任务，后处理接口就能直接使用它：

```go
f, _ := os.Open("./character.fbx")
defer f.Close()
info, _ := f.Stat()
uploaded, err := client.UploadLargeFile(ctx, f, info.Size(), "fbx")

importID, err := client.ImportModel(ctx, tripo3d.ImportModelParams{Input: uploaded.FileToken})
client.WaitForTask(ctx, importID, tripo3d.WaitOptions{})
rigID, err := client.RigModel(ctx, tripo3d.RigModelParams{Input: importID})
```

### 对话式分割 Mask

在会话里用自然语言描述图片怎么分部件，查看生成的 Mask，不满意就继续提要求。选定的 Mask 可以直接用于 `SegmentMesh`：

```go
session, err := client.CreateSegmentMaskSession(ctx, tripo3d.SegmentMaskSessionParams{Image: imageToken})
if err != nil {
	log.Fatal(err)
}

// 画一张 Mask 通常需要 30–90 秒。
reply, err := client.SendSegmentMaskMessage(ctx, session.SessionID, "把底座和立柱分成不同部件", tripo3d.SegmentMaskMessageOptions{
	OnProgress: func(text string) { log.Print(text) },
})

// 出错时也务必结束会话，结束时才会结算积分。
var version *int64
if err == nil && reply.Type == tripo3d.SegmentMaskReplyMask {
	version = tripo3d.Int64(reply.MaskVersion)
}
result, err := client.FinishSegmentMaskSession(ctx, session.SessionID, version)
if err != nil {
	log.Fatal(err)
}
log.Printf("实扣积分: %v", result.ChargedCredits)

// 选定版本后，会话 ID 可以直接作为参考图。
if result.TaskStatus == tripo3d.TaskStatusSuccess {
	segmentID, err := client.SegmentMesh(ctx, tripo3d.SegmentMeshParams{
		Input:    modelID,
		RefImage: tripo3d.String(session.SessionID),
	})
}
```

建会话会预扣 200 积分。结束时按每张 Mask 15 积分 + 每轮 4 积分结算，最多 200，其余退回；版本传 `nil` 表示不选 Mask 直接结束。每个会话最多 8 张 Mask、20 轮、20 分钟。即使客户端超时设得更短，发消息也会最多等待 300 秒；结果不明的失败不会自动重发。达到张数或轮次上限时，回复类型是 `limit_reached`，会话此时已经结算，再次结束只会返回相同结果。

### 给任务打标签

所有创建 v3 任务的方法都支持 `Metadata`（字符串键值对）和 `ExternalTaskID`（你自己的 ID）。任务查询、webhook 和 `GetUsageHistory` 会原样返回它们，方便与自己的系统对账：

```go
taskID, err := client.TextToModel(ctx, tripo3d.TextToModelParams{
	Prompt:         "一把木椅",
	Metadata:       map[string]string{"project": "demo"},
	ExternalTaskID: tripo3d.String("order-1024"),
})
```

它们只是标签：`ExternalTaskID` 不会对重复提交去重。

---

## 端到端流水线：游戏就绪角色

```go
// 1. 图生 3D（P 系列低面拓扑，游戏/移动端友好）
modelID, _ := client.ImageToModel(ctx, tripo3d.ImageToModelParams{
	Input:     tripo3d.File("https://example.com/hero.png"),
	Model:     tripo3d.String(tripo3d.ModelVersionP2),
	FaceLimit: tripo3d.Int64(5000),
	Texture:   tripo3d.Bool(true),
})
client.WaitForTask(ctx, modelID, tripo3d.WaitOptions{})

// 2. 检查是否可绑骨
checkID, _ := client.RigCheck(ctx, tripo3d.RigCheckParams{Input: modelID})
check, _ := client.WaitForTask(ctx, checkID, tripo3d.WaitOptions{})
if !check.Output.IsRiggable() {
	log.Fatal("该模型不可绑骨")
}

// 3. 自动绑骨（Mixamo 命名 → 可直接导入 Unity / Unreal）
rigID, _ := client.RigModel(ctx, tripo3d.RigModelParams{
	Input:   modelID,
	Model:   tripo3d.String(tripo3d.RigModelV30),
	RigType: tripo3d.String(check.Output.RigType),
	Spec:    tripo3d.String(string(tripo3d.RigSpecMixamo)),
})
client.WaitForTask(ctx, rigID, tripo3d.WaitOptions{})

// 4. 烘焙预设动画
animID, _ := client.RetargetAnimation(ctx, tripo3d.RetargetAnimationParams{
	Input:      rigID,
	Animations: []string{string(tripo3d.AnimationIdle), string(tripo3d.AnimationWalk), string(tripo3d.AnimationRun)},
	OutFormat:  tripo3d.String(string(tripo3d.AnimOutFormatGLB)),
})
anim, _ := client.WaitForTask(ctx, animID, tripo3d.WaitOptions{})

fmt.Println("带动画的 GLB URLs：", anim.Output.ModelURLs)
```

**开发者小贴士：**
- 绑骨前**务必**先调 `RigCheck`，可以拿到推荐的 `RigType` 并避免直接调 `RigModel` 失败。
- 轮询频率建议 **2s** 一次，**不要超过 1 次/秒**，否则可能被限流。
- Unity / Unreal 使用 `RigSpecMixamo`；自建流水线用 `RigSpecTripo`。
- 一次 `RetargetAnimation` 最多传 **5 个** 预设动画（超过会在本地直接报错，不会发出请求）。

---

## 错误处理

```go
import "errors"

taskID, err := client.TextToModel(ctx, params)
if err != nil {
	var apiErr *tripo3d.APIError
	var chatErr *tripo3d.ChatError // 只有对话方法会返回
	var reqErr *tripo3d.RequestError
	switch {
	case errors.As(err, &apiErr):
		log.Printf("API 错误 %d：%s — %s（request_id=%s）", apiErr.Code, apiErr.Message, apiErr.Suggestion, apiErr.RequestID)
	case errors.As(err, &chatErr):
		log.Printf("对话错误 %s：%s", chatErr.Code, chatErr.Message)
	case errors.As(err, &reqErr):
		log.Printf("传输错误：HTTP %d — %s", reqErr.StatusCode, reqErr.Body)
	default:
		log.Print(err)
	}
}

task, err := client.WaitForTask(ctx, taskID, tripo3d.WaitOptions{Timeout: 5 * time.Minute})
if err != nil {
	var taskErr *tripo3d.TaskError
	var timeoutErr *tripo3d.TimeoutError
	switch {
	case errors.As(err, &taskErr):
		log.Printf("任务 %s 失败：%s", taskErr.Task.TaskID, taskErr.Task.ErrorMessage)
	case errors.As(err, &timeoutErr):
		log.Printf("任务 %s 在 %s 内未完成", timeoutErr.TaskID, timeoutErr.Timeout)
	default:
		log.Print(err)
	}
}
```

用 `context.WithTimeout` / `context.WithCancel` 取消轮询 —— `WaitForTask` 在每次循环都会检查 `ctx.Done()`。

### 常见错误码

| code | 含义 | 建议 |
| --- | --- | --- |
| `0` | 成功 | — |
| `1xxx` | 参数 / 认证错误 | 检查 `APIKey` 与请求参数 |
| `2010` | 积分不足 | 前往控制台充值 |
| `429` | 请求过于频繁 | 降低并发或延长轮询间隔（SDK 会自动退避重试） |
| `5xx` | 服务端错误 | SDK 会自动重试，仍失败请稍后再试 |

---

### 重试与重复提交

任务创建接口按提交次数计费,因此 SDK 绝不会重放一个服务端可能已经收下的请求。只有在**能证明请求从未被处理**时才重试——连接被拒绝、DNS 解析失败,或服务端明确返回 `429` / `503`。而语义不明的失败(发送途中连接被重置、超时、`500` / `502` / `504`)会让非幂等请求立即失败;幂等的读请求则照常重试。

任务创建失败且状态不明时,错误上会带标记,让你能区分"确定失败"和"状态不确定":

```go
taskID, err := client.ImageToImage(ctx, params)
if err != nil {
    var reqErr *tripo3d.RequestError
    if errors.As(err, &reqErr) && reqErr.Indeterminate {
        // The submission may have gone through. Check ListTasks rather
        // than resubmitting.
        return err
    }
    // Definitely failed; safe to retry yourself.
}
```

此时应先去任务列表核对,不要盲目重发——盲目重试正是重复扣费的根源。

---

## Webhook

除了轮询，也可以在控制台配置一个地址，让 Tripo 主动推送 `task.completed`、`task.failed` 和 `balance.low` 事件。处理前先用该地址的签名密钥（`whsec_…`）校验每次推送，并且必须传入原样收到的请求体：

```go
http.HandleFunc("/tripo", func(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	event, err := tripo3d.VerifyWebhook(body, r.Header.Get(tripo3d.WebhookSignatureHeader), secret, tripo3d.WebhookOptions{})
	if err != nil {
		http.Error(w, "bad signature", http.StatusBadRequest)
		return
	}
	if event.Type == tripo3d.WebhookTaskCompleted {
		task, _ := event.Task()
		log.Print(task.PrimaryModelURL())
	}
	w.WriteHeader(http.StatusOK)
})
```

`VerifyWebhook` 还会拒绝时间戳与当前时间相差超过 5 分钟的推送，以防重放。推送失败会重试，所以请用 `Tripo-Webhook-Delivery`（`WebhookDeliveryHeader`）去重。

---

## 与大语言模型对话

`CreateChatCompletion` 和 `StreamChatCompletion` 通过 Tripo 的 OpenAI 兼容接口调用 OpenAI、Anthropic、Google 等厂商的大语言模型，用同一份积分付费。可用模型用 `ListChatModels` 查询。

```go
params := tripo3d.ChatCompletionParams{
	Model: "gpt-4.1-mini", // any ID from ListChatModels
	Messages: []tripo3d.ChatMessage{
		{Role: tripo3d.ChatRoleSystem, Content: "你为 3D 生成器写提示词。"},
		{Role: tripo3d.ChatRoleUser, Content: "写一条宝箱的提示词。"},
	},
	MaxCompletionTokens: tripo3d.Int64(512),
}
reply, err := client.StreamChatCompletion(ctx, params, func(chunk *tripo3d.ChatChunk) {
	fmt.Print(chunk.Text())
})
if err != nil {
	log.Fatal(err)
}
log.Printf("%d tokens, task %s", reply.Usage.TotalTokens, reply.TaskID)

// 继续对话时，把回复和下一个问题追加进去。
params.Messages = append(params.Messages, reply.Choices[0].Message,
	tripo3d.ChatMessage{Role: tripo3d.ChatRoleUser, Content: "改成低多边形风格。"})
```

消息里可以带图片，模型也可以调用你的函数：

```go
params := tripo3d.ChatCompletionParams{
	Model: "gpt-4.1-mini",
	Messages: []tripo3d.ChatMessage{{Role: tripo3d.ChatRoleUser, Parts: []tripo3d.ChatContentPart{
		tripo3d.ChatText("照这张图生成一把椅子。"),
		tripo3d.ChatImage("https://example.com/chair.png"),
	}}},
	Tools: []tripo3d.ChatTool{{
		Name:        "generate_model",
		Description: "Generate a 3D model from a text prompt",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{"prompt": map[string]interface{}{"type": "string"}},
			"required":   []string{"prompt"},
		},
	}},
}
reply, err := client.CreateChatCompletion(ctx, params)
if err != nil {
	log.Fatal(err)
}
message := reply.Choices[0].Message
params.Messages = append(params.Messages, message)
for _, call := range message.ToolCalls {
	result := runTool(call.Function.Name, call.Function.Arguments) // arguments 是 JSON 文本，可能不合法
	params.Messages = append(params.Messages, tripo3d.ChatMessage{
		Role: tripo3d.ChatRoleTool, ToolCallID: call.ID, Content: result,
	})
}
reply, err = client.CreateChatCompletion(ctx, params)
```

- **计费**：按 token 计费，推理 token 也算。请求开始时会按 `MaxCompletionTokens`（未设置时为 4096）预扣积分，用不完的部分会退回。所以余额较低时，实际花费很少的请求也可能被拒绝，调小这个值可以减少预扣。但设得太小，推理模型可能还没输出文字就用完了额度。
- **时限**：`CreateChatCompletion` 最长 60 秒，`StreamChatCompletion` 最长 300 秒，长回复请用流式。提前中断流式请求，已生成的部分仍会计费。
- **图片和文件**：只能放在 user 消息里。`ChatImage` 接受公网 URL 或 `data:` URI，`ChatFile` 只接受 `data:` URI，都不支持 `file_token`。请求体最大 4 MiB。
- **标签**：不支持 `Metadata` 和 `ExternalTaskID`。可以用返回的 `TaskID` 在用量记录里找到这次调用。
- **错误**：类型是 `*ChatError`，其中的 `code` 是字符串。

也可以把任意 OpenAI 客户端指向 `<base URL>/openai`，用你的 Tripo API Key 调用。

## OpenAI 兼容的图像接口

Tripo 还按 OpenAI Images API 协议提供文生图和图生图，地址是 `<base URL>/openai`（例如 `https://openapi.tripo3d.com/v3/openai`）。本 SDK 不封装这部分：把任意 OpenAI 客户端（比如官方的 [openai-go](https://github.com/openai/openai-go)）指向这个地址，用你的 Tripo API Key 即可。只接受 `gpt-image-2`、`gpt-image-2.5-flare` 和 `gpt-image-2.5-sunburst` 三个模型名。图片一律以加签 URL 返回，不返回 `b64_json`，也没有 `usage` 字段；计费与 `TextToImage` / `ImageToImage` 相同。

## 常量枚举

```go
tripo3d.TaskStatusSuccess              // "success"
tripo3d.AnimationWalk                  // "preset:walk"
tripo3d.RigTypeBiped                   // "biped"
tripo3d.RigSpecMixamo                  // "mixamo"
tripo3d.ModelVersionH31                // "v3.1-20260211"
tripo3d.ModelVersionP2                 // "P2-20260801"
tripo3d.ImageModelSeedreamV5           // "seedream_v5"
tripo3d.ImageModelChatImage25Sunburst  // "chat_image_2.5_sunburst"
tripo3d.OutputFormatFBX                // "FBX"
```

### 3D 生成模型

| 常量 | 取值 | 说明 |
| --- | --- | --- |
| `ModelVersionH35` | `v3.5-20261108` | 最新旗舰，细节最好，三角面上限 200 万，也是唯一支持 `Upscale` 的模型。不支持 `Quad` 和 `SmartLowPoly` |
| `ModelVersionH31` | `v3.1-20260211` | 高精度版本，也支持四边面与智能低模。`TextToModel`、`ImageToModel`、`MultiviewToModel` 在未设置 `Model` 时自动发送它 |
| `ModelVersionH30` | `v3.0-20250812` | 稳定版，支持高级特性 |
| `ModelVersionP1` | `P1-20260311` | 低面数，干净拓扑 |
| `ModelVersionP2` | `P2-20260801` | 新一代 P 系列，原生四边面输出 |

`Quad` 只有 H3.1、H3.0 和 `ModelVersionP2` 支持，传给 `ModelVersionP1` 会返回 `400`。P1 同样不支持 `SmartLowPoly`、`GenerateParts` 和 `GeometryQuality`。

另外，开启 `Quad` 会把输出格式强制为 **FBX** 而非 GLB，所以请从 `ModelURL` 推导扩展名，不要假定是 `.glb` —— 用 `downloaded.Filename(name)` 即可。

### 贴图、绑骨与后处理模型

| 常量组 | 用于 | 说明 |
| --- | --- | --- |
| `TextureVersionV35` / `V30` / `S10` | 生成接口的 `TextureVersion`、`TextureModel` 的 `Model` | 服务端默认 V3.5；传 V3.0 也按 V3.5 执行；S1.0 是最新的贴图模型，只支持 `standard` 质量 |
| `RigModelV10` / `V25` / `V30` | `RigModel` | 未设置 `Model` 时 `RigModel` 会发送 `RigModelV30`。只有 V3.0 支持 `RigTypeOthers` 以及 `actorcore` / `unity` / `unreal` / `vrm` 骨骼规范 |
| `DecimateModelV10` / `V20` / `V30` / `V40` | `DecimateMesh` | 服务端默认 V2.0；`SmartUV` 只能配合 V3.0 或 V4.0 |
| `SegmentModelV2` | `SegmentMesh` | 服务端默认版本 |
| `CompletionAI` / `CompletionQuickCap` | `CompleteMesh.CompletionMode` | AI 补全（默认）或快速封口 |
| `FBXPresetBlender` / `3dsMax` / `Mixamo` / `BakeScale` | `ConvertModel.FBXPreset` | FBX 兼容性预设 |
| `ScaleModeFactor` / `Height` / `LongestSide` | `ConvertModel.ScaleMode` | 须与 `ScaleValue` 同时传：倍数，或以**米**为单位的目标尺寸。不能与旧参数 `ScaleFactor` 同用 |
| `TexturePackagingEmbedded` / `Zip` | `ConvertModel.TexturePackaging` | 仅限 FBX 输出：贴图嵌在文件里（默认），或输出一个包含 FBX 和贴图目录的 ZIP |
| `SegmentationModePart` / `Color` | `SegmentMesh.SegmentationMode` | 按部件拆分（默认）或按颜色区域拆分；按颜色时必须传 `Prompt`，且不能带参考图 |

重新贴图使用嵌套的 `TexturePrompt`。`Text`、`Image`、`Images` 三者互斥，`StyleImage` 只能和 `Text` 搭配：

```go
client.TextureModel(ctx, tripo3d.TextureModelParams{
	Input:         modelID,
	Model:         tripo3d.String(tripo3d.TextureVersionV35),
	TexturePrompt: &tripo3d.TexturePrompt{Text: "weathered red paint"},
})
```

旧的顶层字段 `TextPrompt`、`ImagePrompt`、`StyleImage` 已废弃。服务端会忽略顶层的这几个字段，所以 `TextureModel` 会自动把它们移进 `TexturePrompt`；1.0 版会删除。

### 生图模型

用于 `TextToImage` 与 `ImageToImage`。

| 常量 | 取值 | 说明 |
| --- | --- | --- |
| `ImageModelSeedreamV5` | `seedream_v5` | 最强编辑、风格迁移与多图融合 |
| `ImageModelBanana` | `banana` | 快速 |
| `ImageModelBananaPro` | `banana_pro` | 更高质量 |
| `ImageModelBanana2` | `banana2` | 最新快速选项 |
| `ImageModelChatImage2` | `chat_image_2` | 质量最佳 |
| `ImageModelChatImage25Flare` | `chat_image_2.5_flare` | 2.5 系列速度档 |
| `ImageModelChatImage25Sunburst` | `chat_image_2.5_sunburst` | 2.5 系列精修档 |

部分参数是分模型的：`Quality` 仅 `chat_image_2` 和两个 2.5 模型支持（其它模型传入会直接报错），`Background` 仅两个 2.5 模型支持，`AspectRatio` 仅 banana 系列支持 —— seedream 和 chat_image 请改用 `Size` 控制出图尺寸。

`chat_image_1` 与 `chat_image_1.5` 未收录：它们已分别于 2026-10-23 和 2026-12-01 下线。

---

## 运行示例

```bash
export TRIPO_API_KEY="tsk_..."

go run ./examples/text-to-model "一个木质藏宝箱"
go run ./examples/image-to-model ./hero.png
go run ./examples/rig-and-animate https://example.com/hero.png
```

## 开发

```bash
go build ./...
go vet ./...
go test ./...     # 完全 hermetic —— 用 httptest.Server 模拟 HTTP 层，无需真实 API Key
```

源码结构：

```
client.go       # Client、NewClient、任务/账户/下载相关方法
generation.go   # 文本/图片/多视角 -to-model + 图像生成参数与方法
postprocess.go  # models/texture、models/convert、mesh/* 参数与方法
segmentmask.go  # 分割会话的参数、方法与事件流解析
animation.go    # rig-check、rig、retarget 参数与方法
http.go         # net/http 封装（重试 + envelope 解析）
chat.go         # 对话的类型、方法与流式解析
errors.go       # APIError、ChatError、RequestError、TaskError、TimeoutError
constants.go    # TaskStatus、Animation、RigType、RigSpec、ModelVersion……
types.go        # Task、TaskOutput、Balance、FileDescriptor……
helpers.go      # Bool/String/Int64/Float64 指针辅助函数
examples/       # 端到端示例（每个示例是独立的 main 包）
client_test.go  # 基于 httptest 的单元测试
```

---

## 相关链接

- API 文档：https://developers.tripo3d.com/zh/docs/introduction
- API 端点（国内）：`https://openapi.tripo3d.com/v3`
- API 端点（海外）：`https://openapi.tripo3d.ai/v3`

## 许可协议

MIT —— 见 `LICENSE`。
