// Command gold_eval 是 Q3-01 的真实模型金标评分工具（独立 main，不进入 go test 默认用例）。
//
// 用法：
//
//	设置 AILENS_BASE_URL 与 AILENS_TOKEN 后运行：
//	  cd tests && go run ./tools/gold_eval
//
// 行为：
//   - 读取环境变量 AILENS_BASE_URL / AILENS_TOKEN（缺任一项时打印用法并退出 0）；
//   - 与 backend 共用同一份 testdata/gold（默认 G-01/G-03/G-06，可用 -rooms 或 AILENS_ROOMS 覆盖）；
//   - 向目标实例同步每个金标会话（create_split_job=true），轮询 A-17 等 job 终态；
//   - 拉 A-08/A-09 片段，与金标 questions[] 的 [start_seq_no,end_seq_no] 计算 IoU（≥0.8 记命中，贪心一对一）；
//   - 输出每段明细（金标段 / 最匹配预测段 / IoU / HIT|MISS / 多余预测段）与汇总；
//   - 结束只清理本次自己创建的会话数据（会话 id 由本次 sync 响应得到，不触碰库内其他数据）。
//
// 隐私与密钥边界：本程序不读取、不打印任何模型 API key；真实模型由运行实例自行注入配置。
// 只读取如下的运行配置环境变量：AILENS_BASE_URL、AILENS_TOKEN、AILENS_GOLD_DIR、AILENS_ROOMS、
// AILENS_MYSQL_BIN、AILENS_DB_HOST/PORT/USER/PASSWORD/NAME。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ai-conversation-lens/tests/api"
)

const (
	defaultRooms      = "G-01,G-03,G-06"
	defaultMySQLBin   = `D:\builder\MySQL80\bin\mysql.exe`
	defaultDBHost     = "127.0.0.1"
	defaultDBPort     = "3307"
	defaultDBName     = "ai_lens_dev"
	defaultDBUser     = "root"
	hitThreshold      = 0.8
	overallTargetRate = 0.75
	prefixBase        = "q305-gold-"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "gold_eval：用金标 G-01/G-03/G-06 给目标实例的拆分结果打分（IoU ≥0.8 记命中）。")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "用法：")
	fmt.Fprintln(w, "  1. 先设置环境变量（缺任一必填项时只打印本用法并以退出码 0 结束）：")
	fmt.Fprintln(w, "       AILENS_BASE_URL=http://127.0.0.1:8081   # 目标实例基址（不含 /api/v1）")
	fmt.Fprintln(w, "       AILENS_TOKEN=<该实例的访问令牌>")
	fmt.Fprintln(w, "  2. 在 tests 目录运行：go run ./tools/gold_eval [选项]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "选项：")
	fmt.Fprintln(w, "  -rooms G-01,G-03,G-06   参与评分的金标会话（默认 G-01,G-03,G-06，也可用环境变量 AILENS_ROOMS）")
	fmt.Fprintln(w, "  -gold-dir <dir>         金标目录（默认自动查找 testdata/gold，也可用环境变量 AILENS_GOLD_DIR）")
	fmt.Fprintln(w, "  -timeout 180s           单个 job 等待终态的最长时间")
	fmt.Fprintln(w, "  -poll 500ms             轮询 job 状态的间隔")
	fmt.Fprintln(w, "  -keep                   保留本次创建的会话数据（默认结束后清理）")
	fmt.Fprintln(w, "  -strict                 总体命中率低于 75% 时以退出码 3 结束")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "说明：本工具不读取、不打印任何模型 API key；真实模型由目标实例的启动配置注入。")
	fmt.Fprintln(w, "      清理自己创建的会话数据优先用本机 mysql 客户端（AILENS_MYSQL_BIN / AILENS_DB_*），")
	fmt.Fprintln(w, "      找不到客户端时退化为调用 A-11 删除问题，并明确提示会话/消息行仍需手工清理。")
}

func envTrim(name string) string { return strings.TrimSpace(os.Getenv(name)) }

func run(args []string) int {
	fs := flag.NewFlagSet("gold_eval", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	roomsFlag := fs.String("rooms", "", "金标会话列表，逗号分隔")
	goldDirFlag := fs.String("gold-dir", "", "金标目录")
	timeoutFlag := fs.Duration("timeout", 180*time.Second, "单 job 等待终态超时")
	pollFlag := fs.Duration("poll", 500*time.Millisecond, "轮询间隔")
	keepFlag := fs.Bool("keep", false, "保留本次创建的会话数据")
	strictFlag := fs.Bool("strict", false, "命中率低于 75% 时退出码 3")
	helpFlag := fs.Bool("h", false, "显示用法")
	helpLong := fs.Bool("help", false, "显示用法")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(os.Stderr, "参数错误：%v\n\n", err)
		printUsage(os.Stdout)
		return 2
	}
	if *helpFlag || *helpLong {
		printUsage(os.Stdout)
		return 0
	}

	baseURL := envTrim("AILENS_BASE_URL")
	token := envTrim("AILENS_TOKEN")
	if baseURL == "" || token == "" {
		missing := make([]string, 0, 2)
		if baseURL == "" {
			missing = append(missing, "AILENS_BASE_URL")
		}
		if token == "" {
			missing = append(missing, "AILENS_TOKEN")
		}
		fmt.Fprintf(os.Stdout, "缺少必填环境变量：%s，未执行评分。\n\n", strings.Join(missing, "、"))
		printUsage(os.Stdout)
		return 0
	}

	roomsRaw := strings.TrimSpace(*roomsFlag)
	if roomsRaw == "" {
		roomsRaw = envTrim("AILENS_ROOMS")
	}
	if roomsRaw == "" {
		roomsRaw = defaultRooms
	}
	roomIDs := splitCSV(roomsRaw)
	if len(roomIDs) == 0 {
		fmt.Fprintln(os.Stderr, "评分会话列表为空（-rooms / AILENS_ROOMS）")
		return 2
	}

	goldDir := strings.TrimSpace(*goldDirFlag)
	if goldDir == "" {
		goldDir = envTrim("AILENS_GOLD_DIR")
	}
	if goldDir == "" {
		goldDir = discoverGoldDir()
	}
	if goldDir == "" {
		fmt.Fprintln(os.Stderr, "找不到金标目录：请用 -gold-dir 或 AILENS_GOLD_DIR 指定包含 index.json 的 testdata/gold 目录")
		return 1
	}
	set, err := api.LoadGoldenSet(goldDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载金标失败（%s）：%v\n", goldDir, err)
		return 1
	}

	timeout := *timeoutFlag
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	poll := *pollFlag
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}

	e := &evaluator{
		client: api.NewClient(api.Config{
			BaseURL: strings.TrimRight(baseURL, "/"),
			Token:   token,
			Timeout: 120 * time.Second,
		}),
		goldDir:   goldDir,
		timeout:   timeout,
		poll:      poll,
		keep:      *keepFlag,
		runID:     strconv.FormatInt(time.Now().UnixNano(), 36),
		httpWait:  120 * time.Second,
		startedAt: time.Now(),
	}

	fmt.Printf("AI Conversation Lens · 金标拆分评分（gold_eval）\n")
	fmt.Printf("目标实例：%s（令牌已设置，不显示）\n", strings.TrimRight(baseURL, "/"))
	fmt.Printf("金标目录：%s\n", goldDir)
	fmt.Printf("评分会话：%s；命中阈值：IoU ≥ %.1f；总体目标：≥ %.0f%%\n\n", strings.Join(roomIDs, ", "), hitThreshold, overallTargetRate*100)

	// 只读检查实例状态（不读取/不打印任何密钥；health/ready 不含密钥）。
	e.printInstanceHealth()

	for _, id := range roomIDs {
		room := set.Room(id)
		if room == nil {
			fmt.Printf("[%s] 跳过：金标集里找不到该会话\n\n", id)
			e.failedRooms = append(e.failedRooms, id)
			continue
		}
		res := e.evalRoom(room)
		e.results = append(e.results, res)
		if res.err != "" {
			e.failedRooms = append(e.failedRooms, id)
		}
	}

	printOverall(e.results, e.failedRooms, e.goldDir, e.startedAt)

	cleanupFailed := false
	if e.keep {
		if len(e.createdConvIDs) > 0 {
			fmt.Printf("\n清理：已指定 -keep，保留本次创建的会话 id=%v（请自行按 tests/README.md §5 清理）\n", e.createdConvIDs)
		}
	} else {
		cleanupFailed = !e.cleanupAll()
	}

	if len(e.failedRooms) > 0 {
		fmt.Fprintf(os.Stderr, "\n存在未完成/出错的会话：%s（见上方明细）\n", strings.Join(e.failedRooms, ", "))
	}
	if cleanupFailed {
		return 1
	}
	if len(e.failedRooms) > 0 {
		return 1
	}
	if *strictFlag {
		total, hit := e.totalGoldAndHit()
		if total == 0 || float64(hit)/float64(total) < overallTargetRate {
			return 3
		}
	}
	return 0
}

func splitCSV(raw string) []string {
	out := make([]string, 0)
	for _, p := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// discoverGoldDir 按常见相对位置查找 testdata/gold（与 backend 共用同一份目录）。
func discoverGoldDir() string {
	for _, cand := range []string{"testdata/gold", "../../testdata/gold", "../testdata/gold", "../../../testdata/gold"} {
		if st, err := os.Stat(filepath.Join(cand, "index.json")); err == nil && !st.IsDir() {
			if abs, aerr := filepath.Abs(cand); aerr == nil {
				return abs
			}
			return cand
		}
	}
	return ""
}

type evaluator struct {
	client         *api.Client
	goldDir        string
	timeout        time.Duration
	poll           time.Duration
	httpWait       time.Duration
	keep           bool
	runID          string
	startedAt      time.Time
	createdConvIDs []uint64
	results        []roomResult
	failedRooms    []string
}

type roomResult struct {
	roomID       string
	convID       uint64
	jobID        uint64
	jobStatus    string
	jobSummary   string
	predicted    []predSegment
	goldTotal    int
	hit          int
	rate         float64
	err          string
	goldMatches  []goldMatch
	unmatchedPre []predSegment
}

type predSegment struct {
	questionID uint64
	occID      uint64
	start      int
	end        int
	title      string
}

type goldMatch struct {
	goldID    string
	goldStart int
	goldEnd   int
	goldTitle string
	best      *predSegment
	iou       float64
	hit       bool
	matchedID uint64 // 命中的 gold 段对应的预测片段 occID（未命中为 0）
}

// ---------- 同步请求/响应（镜像 docs/03 A-03，不 import 后端） ----------

type syncConversation struct {
	Platform               string `json:"platform"`
	PlatformConversationID string `json:"platform_conversation_id"`
	Title                  string `json:"title"`
	URL                    string `json:"url"`
	IsDeletedOnPlatform    bool   `json:"is_deleted_on_platform"`
}

type syncMessage struct {
	ClientIndex       int     `json:"client_index"`
	Role              string  `json:"role"`
	Content           string  `json:"content"`
	ContentFormat     string  `json:"content_format,omitempty"`
	PlatformMessageID *string `json:"platform_message_id,omitempty"`
	MessageTime       *string `json:"message_time,omitempty"`
	CollectedAt       string  `json:"collected_at"`
	IsIncomplete      bool    `json:"is_incomplete,omitempty"`
}

type syncOptions struct {
	CreateSplitJob *bool `json:"create_split_job,omitempty"`
}

type syncRequest struct {
	ClientVersion  string           `json:"client_version"`
	AdapterVersion string           `json:"adapter_version"`
	CollectedAt    string           `json:"collected_at"`
	Conversation   syncConversation `json:"conversation"`
	Messages       []syncMessage    `json:"messages"`
	Options        syncOptions      `json:"options"`
}

type syncResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		ConversationID uint64 `json:"conversation_id"`
		Batch          struct {
			Inserted int `json:"inserted"`
			Rejected int `json:"rejected"`
		} `json:"batch"`
		SplitJob *struct {
			ID     uint64 `json:"id"`
			Status string `json:"status"`
		} `json:"split_job"`
	} `json:"data"`
}

type jobResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		ID            uint64  `json:"id"`
		Status        string  `json:"status"`
		Attempt       int     `json:"attempt"`
		MaxAttempts   int     `json:"max_attempts"`
		ErrorCode     *string `json:"error_code"`
		ErrorMessage  *string `json:"error_message"`
		Provider      *string `json:"provider"`
		Model         *string `json:"model"`
		PromptVersion *string `json:"prompt_version"`
		SkillVersion  *string `json:"skill_version"`
		DurationMS    *int64  `json:"duration_ms"`
	} `json:"data"`
}

type questionListResponse struct {
	Code int `json:"code"`
	Data struct {
		Items []struct {
			ID    uint64 `json:"id"`
			Title string `json:"title"`
		} `json:"items"`
	} `json:"data"`
}

type questionDetailResponse struct {
	Code int `json:"code"`
	Data struct {
		ID          uint64 `json:"id"`
		Title       string `json:"title"`
		Occurrences []struct {
			ID             uint64 `json:"id"`
			ConversationID uint64 `json:"conversation_id"`
			StartSeqNo     int    `json:"start_seq_no"`
			EndSeqNo       int    `json:"end_seq_no"`
		} `json:"occurrences"`
	} `json:"data"`
}

// printInstanceHealth 只读探测目标实例状态（不读取/不打印任何密钥）。
func (e *evaluator) printInstanceHealth() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := e.client.GetAnon(ctx, "/health/ready")
	if err != nil {
		fmt.Printf("实例探测：/health/ready 请求失败：%v（继续尝试评分）\n\n", err)
		return
	}
	var env struct {
		Status string `json:"status"`
		Data   struct {
			Status       string `json:"status"`
			DB           string `json:"db"`
			Migration    string `json:"migration"`
			AIConfigured bool   `json:"ai_configured"`
			Worker       string `json:"worker"`
		} `json:"data"`
	}
	_ = json.Unmarshal(resp.Body, &env)
	aiMode := "Mock/未配置真实模型"
	if env.Data.AIConfigured {
		aiMode = "真实模型已配置（密钥不在本工具读取范围）"
	}
	fmt.Printf("实例状态：HTTP %d，status=%s，db=%s，migration=%s，worker=%s，AI=%s\n\n",
		resp.Status, env.Data.Status, env.Data.DB, env.Data.Migration, env.Data.Worker, aiMode)
}

func (e *evaluator) evalRoom(room *api.GoldenRoom) roomResult {
	res := roomResult{roomID: room.ConversationID, goldTotal: len(room.Questions)}
	fmt.Printf("━━━━ %s · %s（%d 条消息，金标 %d 段）━━━━\n", room.ConversationID, room.ConversationTitle, len(room.Messages), len(room.Questions))

	prefix := fmt.Sprintf("%s%s-%s", prefixBase, strings.ToLower(room.ConversationID), e.runID)
	now := time.Now().UTC()
	msgs := make([]syncMessage, 0, len(room.Messages))
	for _, m := range room.Messages {
		pm := prefix + "-" + m.PlatformMessageID
		var mt *string
		if strings.TrimSpace(m.MessageTime) != "" {
			v := m.MessageTime
			mt = &v
		}
		msgs = append(msgs, syncMessage{
			ClientIndex:       m.SeqNo,
			Role:              m.Role,
			Content:           m.Content,
			ContentFormat:     m.ContentFormat,
			PlatformMessageID: &pm,
			MessageTime:       mt,
			CollectedAt:       now.Format(time.RFC3339),
			IsIncomplete:      m.IsIncomplete,
		})
	}
	createJob := true
	platform := strings.TrimSpace(room.Platform)
	if platform == "" {
		platform = "deepseek"
	}
	url := strings.TrimSpace(room.URL)
	if url == "" {
		url = "https://chat.deepseek.com/a/chat/s/" + prefix
	}
	reqBody := syncRequest{
		ClientVersion:  "q301-gold-eval",
		AdapterVersion: "gold-eval",
		CollectedAt:    now.Format(time.RFC3339),
		Conversation: syncConversation{
			Platform:               platform,
			PlatformConversationID: prefix,
			Title:                  room.ConversationTitle,
			URL:                    url,
		},
		Messages: msgs,
		Options:  syncOptions{CreateSplitJob: &createJob},
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		res.err = fmt.Sprintf("序列化同步请求失败：%v", err)
		return res
	}
	ctx, cancel := context.WithTimeout(context.Background(), e.httpWait)
	resp, err := e.client.PostJSON(ctx, "/api/v1/conversations/sync", raw, map[string]string{"Idempotency-Key": prefix + "-idem"})
	cancel()
	if err != nil {
		res.err = fmt.Sprintf("同步请求失败：%v", err)
		fmt.Printf("  同步失败：%v\n\n", err)
		return res
	}
	var sr syncResponse
	if uerr := json.Unmarshal(resp.Body, &sr); uerr != nil {
		res.err = fmt.Sprintf("同步响应无法解析（HTTP %d）", resp.Status)
		fmt.Printf("  %s\n\n", res.err)
		return res
	}
	if resp.Status != http.StatusOK || sr.Code != 0 {
		res.err = fmt.Sprintf("同步失败：HTTP %d code=%d message=%q", resp.Status, sr.Code, sr.Message)
		fmt.Printf("  %s\n\n", res.err)
		return res
	}
	res.convID = sr.Data.ConversationID
	if res.convID != 0 {
		e.createdConvIDs = append(e.createdConvIDs, res.convID)
	}
	if sr.Data.Batch.Rejected != 0 {
		fmt.Printf("  提示：同步 batch.rejected=%d（金标样本含被拒消息？）\n", sr.Data.Batch.Rejected)
	}
	if sr.Data.SplitJob == nil {
		res.err = "同步成功但 split_job=null（实例未创建拆分任务）"
		fmt.Printf("  %s\n\n", res.err)
		return res
	}
	res.jobID = sr.Data.SplitJob.ID
	fmt.Printf("  同步完成：conversation_id=%d，inserted=%d，job=%d\n", res.convID, sr.Data.Batch.Inserted, res.jobID)

	// 等 job 终态。
	jobEnv, jerr := e.waitJob(res.jobID)
	if jerr != nil {
		res.err = jerr.Error()
		fmt.Printf("  %s\n", res.err)
	} else {
		job := jobEnv.Data
		res.jobStatus = job.Status
		res.jobSummary = fmt.Sprintf("status=%s attempt=%d/%d provider=%s model=%s prompt_version=%s skill_version=%s duration_ms=%s error=%s",
			job.Status, job.Attempt, job.MaxAttempts, textOr(job.Provider, "null"), textOr(job.Model, "null"),
			textOr(job.PromptVersion, "null"), textOr(job.SkillVersion, "null"), intOr(job.DurationMS), textOr(job.ErrorCode, "null"))
		fmt.Printf("  job 终态：%s\n", res.jobSummary)
		if job.ErrorMessage != nil && strings.TrimSpace(*job.ErrorMessage) != "" {
			fmt.Printf("  job error_message：%s\n", *job.ErrorMessage)
		}
		if job.Status != "succeeded" && job.Status != "partial" {
			res.err = fmt.Sprintf("job 终态=%s（非 succeeded/partial），评分仅基于当前已落库片段", job.Status)
		}
	}

	// 拉 A-08 列表 + A-09 片段。
	preds, perr := e.fetchPredictions(res.convID)
	if perr != nil {
		res.err = joinErr(res.err, perr.Error())
		fmt.Printf("  拉取片段失败：%v\n\n", perr)
		return res
	}
	res.predicted = preds
	matchRoom(&res, room)
	e.printRoomDetail(&res, room)
	return res
}

func (e *evaluator) waitJob(jobID uint64) (jobResponse, error) {
	deadline := time.Now().Add(e.timeout)
	var last jobResponse
	lastStatus := ""
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		resp, err := e.client.Get(ctx, fmt.Sprintf("/api/v1/jobs/%d", jobID))
		cancel()
		if err != nil {
			return last, fmt.Errorf("查询 job %d 失败：%v", jobID, err)
		}
		var jr jobResponse
		if uerr := json.Unmarshal(resp.Body, &jr); uerr != nil || resp.Status != http.StatusOK || jr.Code != 0 {
			return last, fmt.Errorf("查询 job %d 异常：HTTP %d code=%d message=%q", jobID, resp.Status, jr.Code, jr.Message)
		}
		last = jr
		if jr.Data.Status != lastStatus {
			lastStatus = jr.Data.Status
			fmt.Printf("  ... job %d 状态：%s（attempt=%d）\n", jobID, jr.Data.Status, jr.Data.Attempt)
		}
		if jobTerminal(jr.Data.Status) {
			return jr, nil
		}
		if time.Now().After(deadline) {
			return last, fmt.Errorf("等待 job %d 终态超时（%s），最后 status=%q", jobID, e.timeout, jr.Data.Status)
		}
		time.Sleep(e.poll)
	}
}

// jobTerminal 判定 job 终态（docs/03 2.7.1：succeeded/partial/failed/skipped/canceled）。
func jobTerminal(s string) bool {
	switch s {
	case "succeeded", "partial", "failed", "skipped", "canceled":
		return true
	}
	return false
}

func (e *evaluator) fetchPredictions(convID uint64) ([]predSegment, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	resp, err := e.client.Get(ctx, fmt.Sprintf("/api/v1/questions?conversation_id=%d&page_size=100", convID))
	cancel()
	if err != nil {
		return nil, fmt.Errorf("A-08 列表请求失败：%v", err)
	}
	var list questionListResponse
	if uerr := json.Unmarshal(resp.Body, &list); uerr != nil || resp.Status != http.StatusOK || list.Code != 0 {
		return nil, fmt.Errorf("A-08 列表异常：HTTP %d code=%d", resp.Status, list.Code)
	}
	seen := map[uint64]bool{}
	preds := make([]predSegment, 0, len(list.Data.Items))
	for _, it := range list.Data.Items {
		ctx2, cancel2 := context.WithTimeout(context.Background(), 30*time.Second)
		dresp, derr := e.client.Get(ctx2, fmt.Sprintf("/api/v1/questions/%d", it.ID))
		cancel2()
		if derr != nil {
			return nil, fmt.Errorf("A-09 详情 %d 请求失败：%v", it.ID, derr)
		}
		var d questionDetailResponse
		if uerr := json.Unmarshal(dresp.Body, &d); uerr != nil || dresp.Status != http.StatusOK || d.Code != 0 {
			return nil, fmt.Errorf("A-09 详情 %d 异常：HTTP %d code=%d", it.ID, dresp.Status, d.Code)
		}
		for _, o := range d.Data.Occurrences {
			if o.ConversationID != convID || seen[o.ID] {
				continue // 只统计本次会话的片段（防止多会话问题混入）
			}
			seen[o.ID] = true
			preds = append(preds, predSegment{questionID: d.Data.ID, occID: o.ID, start: o.StartSeqNo, end: o.EndSeqNo, title: d.Data.Title})
		}
	}
	sort.Slice(preds, func(i, j int) bool {
		if preds[i].start != preds[j].start {
			return preds[i].start < preds[j].start
		}
		return preds[i].occID < preds[j].occID
	})
	return preds, nil
}

// iou 计算两个闭区间 [start,end] 的交并比（以消息条数计）。
func iou(aStart, aEnd, bStart, bEnd int) float64 {
	inter := minInt(aEnd, bEnd) - maxInt(aStart, bStart) + 1
	if inter < 0 {
		inter = 0
	}
	lenA := aEnd - aStart + 1
	lenB := bEnd - bStart + 1
	if lenA <= 0 || lenB <= 0 {
		return 0
	}
	union := lenA + lenB - inter
	if union <= 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// matchRoom 用贪心一对一匹配（按 IoU 降序；IoU ≥0.8 记命中）输出每段结果与多余预测段。
func matchRoom(res *roomResult, room *api.GoldenRoom) {
	golds := append([]api.GoldenQuestion(nil), room.Questions...)
	sort.Slice(golds, func(i, j int) bool {
		if golds[i].StartSeqNo != golds[j].StartSeqNo {
			return golds[i].StartSeqNo < golds[j].StartSeqNo
		}
		return golds[i].GoldID < golds[j].GoldID
	})
	nG, nP := len(golds), len(res.predicted)
	mat := make([][]float64, nG)
	for i := range mat {
		mat[i] = make([]float64, nP)
		for j := range res.predicted {
			mat[i][j] = iou(golds[i].StartSeqNo, golds[i].EndSeqNo, res.predicted[j].start, res.predicted[j].end)
		}
	}
	type pair struct {
		g, p int
		v    float64
	}
	pairs := make([]pair, 0, nG*nP)
	for i := 0; i < nG; i++ {
		for j := 0; j < nP; j++ {
			if mat[i][j] > 0 {
				pairs = append(pairs, pair{i, j, mat[i][j]})
			}
		}
	}
	sort.SliceStable(pairs, func(a, b int) bool {
		if pairs[a].v != pairs[b].v {
			return pairs[a].v > pairs[b].v
		}
		if pairs[a].g != pairs[b].g {
			return pairs[a].g < pairs[b].g
		}
		return pairs[a].p < pairs[b].p
	})
	gUsed := make([]bool, nG)
	pUsed := make([]bool, nP)
	hitPredForGold := make([]int, nG)
	for i := range hitPredForGold {
		hitPredForGold[i] = -1
	}
	for _, pr := range pairs {
		if pr.v < hitThreshold || gUsed[pr.g] || pUsed[pr.p] {
			continue
		}
		gUsed[pr.g] = true
		pUsed[pr.p] = true
		hitPredForGold[pr.g] = pr.p
	}

	matches := make([]goldMatch, 0, nG)
	hit := 0
	matchedPred := make([]bool, nP)
	for i, g := range golds {
		gm := goldMatch{goldID: g.GoldID, goldStart: g.StartSeqNo, goldEnd: g.EndSeqNo, goldTitle: g.Title}
		// 最匹配片段：命中则为配对片段，否则取 IoU 最大者（无交集则 nil）。
		bestJ := -1
		bestV := 0.0
		if hitPredForGold[i] >= 0 {
			bestJ = hitPredForGold[i]
			bestV = mat[i][bestJ]
		} else {
			for j := 0; j < nP; j++ {
				if mat[i][j] > bestV {
					bestV = mat[i][j]
					bestJ = j
				}
			}
		}
		gm.iou = bestV
		if bestJ >= 0 && bestV > 0 {
			ps := res.predicted[bestJ]
			gm.best = &ps
		}
		if hitPredForGold[i] >= 0 {
			gm.hit = true
			gm.matchedID = res.predicted[hitPredForGold[i]].occID
			matchedPred[hitPredForGold[i]] = true
			hit++
		}
		matches = append(matches, gm)
	}
	extra := make([]predSegment, 0)
	for j, ps := range res.predicted {
		if !matchedPred[j] {
			extra = append(extra, ps)
		}
	}
	res.goldMatches = matches
	res.goldTotal = nG
	res.hit = hit
	res.unmatchedPre = extra
	if nG > 0 {
		res.rate = float64(hit) / float64(nG)
	}
}

func (e *evaluator) printRoomDetail(res *roomResult, room *api.GoldenRoom) {
	fmt.Printf("  每段明细（贪心一对一，IoU≥%.1f 记命中）：\n", hitThreshold)
	fmt.Printf("    %-8s %-9s %-22s %-7s %s\n", "金标段", "金标区间", "最匹配预测段(问题#片段)", "IoU", "判定")
	for _, m := range res.goldMatches {
		best := "-"
		if m.best != nil {
			best = fmt.Sprintf("q%d#%d [%d-%d]", m.best.questionID, m.best.occID, m.best.start, m.best.end)
		}
		verdict := "MISS"
		if m.hit {
			verdict = "HIT"
		}
		fmt.Printf("    %-8s [%2d-%2d]   %-22s %-7.3f %s\n", m.goldID, m.goldStart, m.goldEnd, best, m.iou, verdict)
	}
	fmt.Printf("  模型输出片段（共 %d 段）：\n", len(res.predicted))
	for _, p := range res.predicted {
		fmt.Printf("    q%d#%d [%2d-%2d] %s\n", p.questionID, p.occID, p.start, p.end, clipRunes(p.title, 34))
	}
	if len(res.unmatchedPre) > 0 {
		fmt.Printf("  多余/未被命中的预测片段（%d 段）：\n", len(res.unmatchedPre))
		for _, p := range res.unmatchedPre {
			fmt.Printf("    q%d#%d [%2d-%2d]\n", p.questionID, p.occID, p.start, p.end)
		}
	}
	fmt.Printf("  会话小计：%d/%d 命中（%.1f%%），预测段数=%d，多余=%d\n", res.hit, res.goldTotal, res.rate*100, len(res.predicted), len(res.unmatchedPre))
	if res.err != "" {
		fmt.Printf("  ⚠ %s\n", res.err)
	}
	fmt.Println()
}

func printOverall(results []roomResult, failedRooms []string, goldDir string, startedAt time.Time) {
	totalG, totalH := 0, 0
	fmt.Println("════════════════ 汇总 ════════════════")
	fmt.Printf("%-8s %-8s %-8s %-9s %-8s %s\n", "会话", "金标段", "命中", "命中率", "预测段", "job")
	for _, r := range results {
		fmt.Printf("%-8s %-8d %-8d %-9s %-8d %s\n", r.roomID, r.goldTotal, r.hit, fmt.Sprintf("%.1f%%", r.rate*100), len(r.predicted), jobSummaryShort(r))
		totalG += r.goldTotal
		totalH += r.hit
	}
	overall := 0.0
	if totalG > 0 {
		overall = float64(totalH) / float64(totalG)
	}
	verdict := "未达标"
	if overall >= overallTargetRate {
		verdict = "达标"
	}
	fmt.Println("--------------------------------------")
	fmt.Printf("合计：%d/%d 命中（%.1f%%）；目标 ≥ %.0f%% → %s\n", totalH, totalG, overall*100, overallTargetRate*100, verdict)
	if len(failedRooms) > 0 {
		fmt.Printf("未完成/出错会话：%s\n", strings.Join(failedRooms, ", "))
	}
	fmt.Printf("金标目录：%s；耗时：%s\n", goldDir, time.Since(startedAt).Round(time.Millisecond))
	fmt.Println("注：IoU 按消息闭区间计算；≥0.8 记命中，贪心一对一匹配；每项结论只代表本次运行实例当时的模型输出。")
}

func jobSummaryShort(r roomResult) string {
	if r.jobID == 0 {
		return "-"
	}
	if r.jobStatus == "" {
		return fmt.Sprintf("job %d 未知", r.jobID)
	}
	return fmt.Sprintf("job %d %s", r.jobID, r.jobStatus)
}

func (e *evaluator) totalGoldAndHit() (int, int) {
	g, h := 0, 0
	for _, r := range e.results {
		g += r.goldTotal
		h += r.hit
	}
	return g, h
}

// ---------- 清理（只清理本次创建的会话数据） ----------

func (e *evaluator) cleanupAll() bool {
	if len(e.createdConvIDs) == 0 {
		return true
	}
	fmt.Printf("\n清理本次创建的会话数据：conversations=%v\n", e.createdConvIDs)
	bin := envTrim("AILENS_MYSQL_BIN")
	if bin == "" {
		if st, err := os.Stat(defaultMySQLBin); err == nil && !st.IsDir() {
			bin = defaultMySQLBin
		}
	}
	if bin != "" {
		ok := true
		for _, convID := range e.createdConvIDs {
			if err := cleanupConversationSQL(bin, convID); err != nil {
				ok = false
				fmt.Fprintf(os.Stderr, "  SQL 清理会话 %d 失败：%v\n", convID, err)
				continue
			}
			fmt.Printf("  会话 %d：已清理归并日志/目录关联/问题/片段/job/同步批/消息/会话\n", convID)
		}
		if ok {
			for _, convID := range e.createdConvIDs {
				if left := queryScalar(bin, fmt.Sprintf(
					"SELECT (SELECT COUNT(*) FROM conversations WHERE id=%d)+(SELECT COUNT(*) FROM messages WHERE conversation_id=%d)+(SELECT COUNT(*) FROM question_occurrences WHERE conversation_id=%d)+(SELECT COUNT(*) FROM split_jobs WHERE conversation_id=%d)", convID, convID, convID, convID)); left != "0" {
					ok = false
					fmt.Fprintf(os.Stderr, "  会话 %d 清理后校验残留=%s（期望 0）\n", convID, left)
				}
			}
		}
		if ok {
			fmt.Println("  清理校验：残留 0")
		}
		return ok
	}

	// 退化路径：找不到 mysql 客户端，用 A-11 删自己会话的问题，并明确提示剩余数据。
	fmt.Println("  未找到 mysql 客户端（AILENS_MYSQL_BIN）：退化为调用 A-11 删除本次创建的问题")
	allOK := true
	for _, convID := range e.createdConvIDs {
		preds, err := e.fetchPredictions(convID)
		if err != nil {
			allOK = false
			fmt.Fprintf(os.Stderr, "  会话 %d 枚举问题失败：%v\n", convID, err)
			continue
		}
		seenQ := map[uint64]bool{}
		for _, p := range preds {
			if seenQ[p.questionID] {
				continue
			}
			seenQ[p.questionID] = true
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			resp, derr := e.client.Do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/questions/%d", p.questionID), nil, api.AuthHeader(e.client.Config().Token))
			cancel()
			if derr != nil || resp.Status >= 400 {
				allOK = false
				fmt.Fprintf(os.Stderr, "  A-11 删除问题 %d 失败：err=%v status=%d\n", p.questionID, derr, resp.Status)
			}
		}
		fmt.Fprintf(os.Stderr, "  ⚠ 会话 %d：问题已尝试经 A-11 删除；M1 暂无 A-07 删除会话接口，conversations/messages/split_jobs/sync_batches 行仍在，请按 tests/README.md §5 用 SQL 按 id 清理\n", convID)
	}
	return allOK
}

func mysqlArgs() []string {
	host := envTrim("AILENS_DB_HOST")
	if host == "" {
		host = defaultDBHost
	}
	port := envTrim("AILENS_DB_PORT")
	if port == "" {
		port = defaultDBPort
	}
	user := envTrim("AILENS_DB_USER")
	if user == "" {
		user = defaultDBUser
	}
	name := envTrim("AILENS_DB_NAME")
	if name == "" {
		name = defaultDBName
	}
	args := []string{"-h", host, "-P", port, "-u", user}
	if pw := os.Getenv("AILENS_DB_PASSWORD"); pw != "" {
		args = append(args, "-p"+pw)
	}
	args = append(args, "-D", name, "--default-character-set=utf8mb4", "-N", "-B")
	return args
}

func cleanupConversationSQL(bin string, convID uint64) error {
	id := strconv.FormatUint(convID, 10)
	stmts := []string{
		"DELETE FROM question_merge_logs WHERE occurrence_id IN (SELECT id FROM question_occurrences WHERE conversation_id = " + id + ")",
		"DELETE qc FROM question_categories qc JOIN question_occurrences o ON o.question_id = qc.question_id WHERE o.conversation_id = " + id,
		"DELETE FROM questions WHERE id IN (SELECT question_id FROM question_occurrences WHERE conversation_id = " + id + ")",
		"DELETE FROM question_occurrences WHERE conversation_id = " + id,
		"DELETE FROM split_jobs WHERE conversation_id = " + id,
		"DELETE FROM sync_batches WHERE conversation_id = " + id,
		"DELETE FROM messages WHERE conversation_id = " + id,
		"DELETE FROM conversations WHERE id = " + id,
	}
	args := append(mysqlArgs(), "-e", strings.Join(stmts, "; "))
	cmd := exec.Command(bin, args...)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%v：%s", err, strings.TrimSpace(errBuf.String()))
	}
	return nil
}

func queryScalar(bin, query string) string {
	args := append(mysqlArgs(), "-e", query)
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		return "ERR:" + strings.TrimSpace(string(out))
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		return ""
	}
	return strings.TrimSpace(lines[0])
}

// ---------- 小工具 ----------

func textOr(p *string, fallback string) string {
	if p == nil || strings.TrimSpace(*p) == "" {
		return fallback
	}
	return *p
}

func intOr(p *int64) string {
	if p == nil {
		return "null"
	}
	return strconv.FormatInt(*p, 10)
}

func joinErr(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "；" + b
}

func clipRunes(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	return string(r[:limit]) + "…"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
