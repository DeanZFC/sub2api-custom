package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

func feedbackKind(text string) string {
	switch normalizeGuideText(text) {
	case "答非所问", "跑题了":
		return "off_topic"
	case "没解决", "没有解决":
		return "unresolved"
	case "回答错误", "答错了":
		return "wrong"
	case "太啰嗦了", "太啰嗦":
		return "verbose"
	case "这个回答不错", "回答不错":
		return "helpful"
	case "误插话", "别插话":
		return "interruption"
	}
	return ""
}

// Feedback always refers to an existing public text answer in this group.
// Neither member identity nor original conversation text is copied into the
// feedback table. Only the latest vote by a member on a given answer counts.
func (s *Service) rateAssistantAnswer(ctx context.Context, c Config, j Job, ref, reason string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := s.lockConfig(ctx, tx)
	if err != nil {
		return err
	}
	if !current.Enabled || c.AppID != current.AppID || current.Sandbox != c.Sandbox || !current.allows(j.GroupID) || j.MemberID == "" {
		return ErrDisabled
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO qq_bot_answer_feedback(app_id,sandbox,group_id,job_id,voter_hash,reason)
	SELECT j.app_id,$2,j.group_id,j.id,$5,$6 FROM qq_bot_message_references r
	JOIN qq_bot_jobs j ON j.id=r.source_job_id AND j.app_id=r.app_id AND j.group_id=r.group_id
	WHERE r.app_id=$1 AND r.group_id=$3 AND (r.message_id=$4 OR r.ref_idx=$4)
	AND j.conversation_sandbox=$2 AND r.shareable AND NOT r.is_image AND r.created_at>NOW()-INTERVAL '24 hours'
	AND j.kind IN ('chat','ambient_chat') AND j.status IN ('completed','running') AND j.result_text<>'' AND j.error=''
	ORDER BY r.created_at DESC LIMIT 1
	ON CONFLICT (job_id,voter_hash) DO UPDATE SET reason=EXCLUDED.reason, updated_at=NOW()`,
		c.AppID, c.Sandbox, j.GroupID, ref, codeHash(c.AppID+"\x00"+j.GroupID+"\x00"+j.MemberID), reason)
	if err != nil {
		return errors.New("反馈记录失败，请稍后重试")
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if n == 0 {
		return s.send(ctx, c, j, "只能评价 24 小时内可公开引用的文字回答。", nil, 1)
	}
	reply := "收到，已记录反馈。"
	if reason == "unresolved" || reason == "wrong" || reason == "off_topic" {
		reply += "可以继续告诉我卡在哪一步，我会换个思路。"
	}
	return s.send(ctx, c, j, reply, nil, 1)
}

var qualityIdentifiers = regexp.MustCompile(`(?:<@!?[^>]{1,128}>|[0-9](?:[ -]?[0-9]){6,}|[A-Za-z0-9_-]{28,}|(?i:https?://)[^\s]+|(?i:短信码|验证码|绑定码|密码|支付口令|订单号|密钥|access[_ -]?token|api[_ -]?key|password|otp)\s*(?:是|为|[:=：])?\s*["']?[a-zA-Z0-9_+./=-]{3,})`)

func qualityText(text string, size int) string {
	return limitText(strings.TrimSpace(qualityIdentifiers.ReplaceAllString(redactAssistantText(text), "[已隐藏]")), size)
}

// Inspect the final prompt, after history trimming and input budgeting.
func knowledgeTitlesFromPrompt(messages []Message) []string {
	var titles []string
	for _, m := range messages {
		if m.Role != "system" || !strings.HasPrefix(m.Content, siteKnowledgeInstructions) {
			continue
		}
		var config SiteKnowledgeConfig
		if json.Unmarshal([]byte(strings.TrimPrefix(m.Content, siteKnowledgeInstructions)), &config) != nil {
			continue
		}
		for _, entry := range config.Entries {
			titles = append(titles, qualityText(entry.Title, 120))
		}
	}
	return titles
}

type AnswerReview struct {
	ID        string    `json:"id"`
	Reason    string    `json:"reason"`
	Question  string    `json:"question"`
	Answer    string    `json:"answer"`
	Model     string    `json:"model"`
	Route     string    `json:"route"`
	Knowledge []string  `json:"knowledge,omitempty"`
	At        time.Time `json:"at"`
}
type AnswerQuality struct {
	Counts   map[string]int `json:"counts"`
	Answers  int            `json:"answers"`
	Reviews  []AnswerReview `json:"reviews"`
	Failures []AnswerReview `json:"failures"`
	Cases    []ReviewCase   `json:"cases"`
}

type ReviewCase struct {
	ID           string `json:"id,omitempty"`
	Question     string `json:"question"`
	Scene        string `json:"scene"`
	Expected     string `json:"expected"`
	ExpectedText string `json:"expected_text,omitempty"`
}

type ReviewScope struct {
	AppID   string `json:"app_id"`
	Sandbox bool   `json:"sandbox"`
	GroupID string `json:"group_id"`
}

func (scope ReviewScope) check(c Config) error {
	if scope.AppID == "" || scope.AppID != c.AppID || scope.Sandbox != c.Sandbox || !c.allows(scope.GroupID) {
		return errors.New("当前机器人或群已变更，请刷新")
	}
	return nil
}

func (s *Service) AnswerQuality(ctx context.Context, scope ReviewScope) (AnswerQuality, error) {
	out := AnswerQuality{Counts: map[string]int{}, Reviews: []AnswerReview{}, Failures: []AnswerReview{}, Cases: []ReviewCase{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := s.loadConfig(ctx, tx)
	if err != nil {
		return out, err
	}
	if err = scope.check(c); err != nil {
		return out, err
	}
	args := []any{scope.AppID, scope.Sandbox, scope.GroupID}
	rows, err := tx.QueryContext(ctx, `SELECT reason,COUNT(*) FROM qq_bot_answer_feedback
	WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND updated_at>NOW()-INTERVAL '30 days'
	GROUP BY reason`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var reason string
		var n int
		if err = rows.Scan(&reason, &n); err != nil {
			return out, err
		}
		out.Counts[reason] = n
		out.Answers += n
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	// Retain counts for 30 days. Text is read only from the original 24-hour
	// hint and delivered reference. Never read a private result or failed payload.
	for _, failed := range []bool{false, true} {
		query := `SELECT j.id,f.reason,j.message_preview,r.content,j.chat_execution,j.autonomous_data,f.updated_at
		FROM qq_bot_answer_feedback f JOIN qq_bot_jobs j ON j.id=f.job_id
		JOIN LATERAL (SELECT content FROM qq_bot_message_references WHERE app_id=f.app_id AND group_id=f.group_id
			AND source_job_id=j.id AND shareable AND NOT is_image AND created_at>NOW()-INTERVAL '24 hours' ORDER BY created_at DESC LIMIT 1) r ON TRUE
		WHERE f.app_id=$1 AND f.sandbox=$2 AND f.group_id=$3 AND j.created_at>NOW()-INTERVAL '24 hours'
		AND j.conversation_sandbox=f.sandbox AND j.group_id=f.group_id AND j.app_id=f.app_id
		ORDER BY f.updated_at DESC LIMIT 50`
		if failed {
			query = `SELECT id,'failed',message_preview,'',chat_execution,autonomous_data,created_at FROM qq_bot_jobs
			WHERE app_id=$1 AND conversation_sandbox=$2 AND group_id=$3 AND created_at>NOW()-INTERVAL '24 hours'
			AND status='failed' AND kind IN ('chat','ambient_chat') AND message_preview<>'' ORDER BY created_at DESC LIMIT 30`
		}
		items, queryErr := tx.QueryContext(ctx, query, args...)
		if queryErr != nil {
			return out, queryErr
		}
		defer items.Close()
		for items.Next() {
			var row AnswerReview
			var chatData, autoData []byte
			if err = items.Scan(&row.ID, &row.Reason, &row.Question, &row.Answer, &chatData, &autoData, &row.At); err != nil {
				return out, err
			}
			if privateCommandText(row.Question, c.CustomCommands...) {
				continue
			}
			row.Question = qualityText(row.Question, 100)
			row.Answer = qualityText(row.Answer, 800)
			var chat ChatExecution
			var auto AutonomousExecution
			_ = json.Unmarshal(chatData, &chat)
			_ = json.Unmarshal(autoData, &auto)
			row.Model, row.Route, row.Knowledge = chat.Model, chat.Route, chat.KnowledgeTitles
			if auto.Model != "" {
				row.Model, row.Route, row.Knowledge = auto.Model, "ambient", auto.KnowledgeTitles
			}
			row.Model = qualityText(row.Model, 200)
			for i, title := range row.Knowledge {
				row.Knowledge[i] = qualityText(title, 120)
			}
			if failed {
				if chat.LastErrorCode != "" {
					row.Reason = chat.LastErrorCode
				}
				out.Failures = append(out.Failures, row)
			} else {
				out.Reviews = append(out.Reviews, row)
			}
		}
		if err = items.Err(); err != nil {
			return out, err
		}
	}
	rows, err = tx.QueryContext(ctx, `SELECT id,question,scene,expected,expected_text FROM qq_bot_review_cases
		WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 ORDER BY created_at DESC,id LIMIT 30`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var row ReviewCase
		if err = rows.Scan(&row.ID, &row.Question, &row.Scene, &row.Expected, &row.ExpectedText); err != nil {
			return out, err
		}
		out.Cases = append(out.Cases, row)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Service) UpdateReviewCase(ctx context.Context, scope ReviewScope, item ReviewCase, remove bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := s.lockConfig(ctx, tx)
	if err != nil {
		return err
	}
	if err = scope.check(c); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,393))`, c.AppID+"-"+scope.GroupID); err != nil {
		return err
	}
	if remove {
		if item.ID == "" {
			return errors.New("请指定要移除的测试题")
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM qq_bot_review_cases WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND id=$4`, scope.AppID, scope.Sandbox, scope.GroupID, item.ID)
	} else {
		item.Question = strings.TrimSpace(item.Question)
		item.ExpectedText = strings.TrimSpace(item.ExpectedText)
		if item.Question == "" || qualityText(item.Question, 600) != item.Question || qualityText(item.ExpectedText, 120) != item.ExpectedText ||
			privateCommandText(item.Question, c.CustomCommands...) || strings.Contains(item.Question, "[已隐藏") || strings.Contains(item.ExpectedText, "[已隐藏") ||
			!validScenario(item.Scene, item.Expected) || item.Expected == "" {
			return errors.New("请核对场景、预期与题目，移除个人信息、指令参数和链接")
		}
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM qq_bot_review_cases WHERE app_id=$1 AND sandbox=$2 AND group_id=$3`, scope.AppID, scope.Sandbox, scope.GroupID).Scan(&count); err != nil {
			return err
		}
		if count >= 30 {
			return errors.New("每群最多 30 条自选测试题，请先移除旧题")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_review_cases(id,app_id,sandbox,group_id,question,scene,expected,expected_text)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, randomID(), scope.AppID, scope.Sandbox, scope.GroupID, item.Question, item.Scene, item.Expected, item.ExpectedText)
	}
	if err != nil {
		return errors.New("测试题保存失败，请检查是否重复")
	}
	return tx.Commit()
}
