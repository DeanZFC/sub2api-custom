package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var siteQueryPageFollowup = regexp.MustCompile("^(?:查看)?第?[[:space:]]*([0-9]{1,5})[[:space:]]*页$")
var assistantModelToken = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/-]{0,199}$`)
var siteQueryModelAlternative = regexp.MustCompile(`^那?\s*([a-zA-Z0-9][a-zA-Z0-9._:/-]{0,199})\s*呢$`)
var siteQueryModelFollowup = regexp.MustCompile("^(?:换成|换为|改查|查一下|查询)[[:space:]]*([A-Za-z0-9][A-Za-z0-9._:/-]{0,199})(?:的价格|价格)?$")

// Reuse only parameters, never an old result or authorization identity.
func siteQueryFollowup(text string, previous SiteQueryDecision) (*siteQuery, bool) {
	text = strings.TrimSpace(mentionPrefix.ReplaceAllString(strings.TrimSpace(text), ""))
	text = strings.TrimRightFunc(text, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("。.!！?？", r) })
	query := siteQuery{Kind: previous.Kind, Model: previous.Model, Activity: previous.Activity, Page: previous.Page}
	if query.Page == 0 || query.Kind != "activity_rules" {
		query.Page = 1
	}
	switch text {
	case "再查一次", "重新查询", "刷新查询", "再查一下":
	case "下一页", "下页":
		if query.Kind != "activity_rules" {
			return nil, false
		}
		query.Page++
	case "上一页", "上页":
		query.Page--
	default:
		if m := siteQueryPageFollowup.FindStringSubmatch(text); m != nil && query.Kind == "activity_rules" {
			query.Page, _ = strconv.Atoi(m[1])
		} else if m := siteQueryModelFollowup.FindStringSubmatch(text); m != nil && query.Kind == "model_price" {
			query.Model = m[1]
		} else if m := siteQueryModelAlternative.FindStringSubmatch(text); m != nil && query.Kind == "model_price" && assistantModelName.MatchString(m[1]) {
			query.Model = m[1]
		} else {
			return nil, false
		}
	}
	if query.Page < 1 || query.validate() != nil {
		return nil, false
	}
	return &query, true
}

// Only the immediately preceding interaction from this member and group can
// continue a delivered query, for ten minutes. Other chats break the chain.
func (s *Service) resolveSiteQueryFollowup(ctx context.Context, c Config, j Job, text string) (*siteQuery, error) {
	if s.db == nil || j.MemberID == "" || j.GroupID == "" {
		return nil, nil
	}
	if _, ok := siteQueryFollowup(text, SiteQueryDecision{Kind: "activity_rules", Page: 2}); !ok {
		if _, ok := siteQueryFollowup(text, SiteQueryDecision{Kind: "model_price", Model: "probe"}); !ok {
			return nil, nil
		}
	}
	previous, err := s.lastDeliveredSiteQuery(ctx, c, j)
	if err != nil || previous == nil {
		return nil, err
	}
	query, _ := siteQueryFollowup(text, *previous)
	return query, nil
}

func (s *Service) lastDeliveredSiteQuery(ctx context.Context, c Config, j Job) (*SiteQueryDecision, error) {
	at := j.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	var raw []byte
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT site_query,status FROM qq_bot_jobs WHERE app_id=$1 AND group_id=$2 AND member_id=$3 AND id<>$4
 AND event_type IN ('GROUP_AT_MESSAGE_CREATE','GROUP_MESSAGE_CREATE','INTERACTION_CREATE')
 AND created_at<=$5 AND created_at>$5::timestamptz-INTERVAL '10 minutes' AND (conversation_sandbox IS NULL OR conversation_sandbox=$6)
 ORDER BY created_at DESC,id DESC LIMIT 1`, c.AppID, j.GroupID, j.MemberID, j.ID, at, c.Sandbox).Scan(&raw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("查询上下文读取失败，请发送完整查询问题。")
	}
	if status != "completed" {
		return nil, nil
	}
	var previous SiteQueryDecision
	if json.Unmarshal(raw, &previous) != nil || previous.Status == "" {
		return nil, nil
	}
	return &previous, nil
}

// A deictic follow-up may use the last successfully queried public model
// name. No result bodies, user identity, numeric prices or private fields are
// supplied to the model. A quote, disabled history or a new topic takes priority.
func (s *Service) withRecentModel(ctx context.Context, c Config, j Job, question string, messages []Message) []Message {
	if s.db == nil || j.ID == "" || j.MemberID == "" || j.AppID != c.AppID || !c.allows(j.GroupID) || c.HistoryMessages == 0 || len([]rune(question)) > 150 || newConversation(question) {
		return messages
	}
	q := normalizeGuideText(question)
	if !containsWord(q, []string{"这个模型", "刚才的模型", "刚才那个模型", "这个型号", "这款模型", "刚查的模型", "它怎么", "它能", "这个怎么用", "这个怎么接入", "这个怎么配置", "this model"}) {
		return messages
	}
	prev, err := s.lastDeliveredSiteQuery(ctx, c, j)
	if err != nil || prev == nil || prev.Kind != "model_price" || prev.Status != "succeeded" || !assistantModelToken.MatchString(prev.Model) || sensitiveAssistantText(prev.Model) {
		return messages
	}
	name, _ := json.Marshal(prev.Model)
	return insertAssistantContext(messages, Message{Role: "system", Content: "这位成员刚才查询的公开模型名是 " + string(name) + "。只用于理解本次指代，不能据此推断价格、可用性或用户权限。"})
}

func (s *Service) recordSiteQuery(ctx context.Context, j *Job, decision SiteQueryDecision) error {
	raw, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	j.SiteQuery = raw
	j.DecisionReason = "site_query:" + decision.Kind
	// The model can recognize a personal query after enqueue. Remove its
	// question from history and previews in the same statement as the audit.
	_, err = s.db.ExecContext(ctx, `WITH removed AS (
        DELETE FROM qq_bot_group_messages WHERE app_id=$4 AND group_id=$5 AND member_id=$6 AND message_key=$7
    ) UPDATE qq_bot_jobs SET decision_reason=$2,site_query=$3,message_preview='' WHERE id=$1`,
		j.ID, j.DecisionReason, string(raw), j.AppID, j.GroupID, j.MemberID, "user:"+j.MessageID)
	return err
}
