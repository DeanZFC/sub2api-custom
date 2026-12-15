package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// An explicit QQ mention can open a short window for the sender's own
// fragments. Do not let concatenation manufacture a command, a personal
// lookup, a confirmation, a quoted instruction or a different addressee.
func directFragment(c Config, e Event, at bool) bool {
	if c.Assistant.DirectMergeSeconds <= 0 || e.Author.Bot || e.GroupID == "" || e.Author.MemberID == "" || !c.Enabled || c.groupLimit(e.GroupID, "chat") <= 0 ||
		e.MessageType == 103 || e.referenceID() != "" || !shareableGroupEvent(e, nil, c.CustomCommands...) ||
		(!at && len(groupMentionIDs(e)) > 0) || len(e.Mentions) > 1 {
		return false
	}
	if len(e.Timestamp) > 0 && string(e.Timestamp) != "null" {
		at := eventTimestamp(e.Timestamp)
		if at.IsZero() || time.Since(at) > 10*time.Second || at.After(time.Now().Add(time.Minute)) {
			return false
		}
	}
	text := strings.TrimSpace(mentionPrefix.ReplaceAllString(autonomousContentText(e), ""))
	_, attachments := eventParts(e)
	if action, _ := memoryRequest(text); action != "" || summaryRequest(text) || naturalHelpRequest(text) || assistantLink.MatchString(text) {
		return false
	}
	if strings.Contains(text, "@") || len(imageAttachments(attachments)) != len(attachments) || len(attachments) > maxInputImages ||
		(text == "" && len(attachments) == 0) || utf8.RuneCountInString(text) > 6000 || newConversation(text) ||
		endsAssistantConversation(c.Autonomous, text) || feedbackKind(text) != "" || naturalAssistantRoute(text, true) != (assistantRoute{}) {
		return false
	}
	if cmd, _ := command(text, c.CustomCommands...); cmd != "" {
		return false
	}
	if kind, _ := assistantWebIntent(text); kind != "" {
		return false
	}
	return true
}

// The reply still targets the signed @ message. A later unmentioned image
// must not change the permission to reply or become a separate paid turn.
func mergeDirectFragments(c Config, first, next Event) (Event, bool) {
	if first.GroupID != next.GroupID || first.Author.MemberID != next.Author.MemberID || first.ID == next.ID {
		return first, false
	}
	content := strings.TrimSpace(autonomousContentText(first) + "\n" + mentionPrefix.ReplaceAllString(autonomousContentText(next), ""))
	images := append(ownImageAttachments(first), ownImageAttachments(next)...)
	if utf8.RuneCountInString(content) > 6000 || len(images) > maxInputImages || privateCommandText(content, c.CustomCommands...) ||
		naturalAssistantRoute(content, true) != (assistantRoute{}) {
		return first, false
	}
	first.Content, first.MsgElements, first.Attachments = content, nil, images
	return first, true
}

// Check for a queued turn before taking the queue lock. Inactive groups do
// not serialize every incoming message. The lock and row condition are shared
// with claimJob, so no running job can be changed or charged twice.
func (s *Service) coalesceDirect(ctx context.Context, c Config, e Event, at bool) (bool, error) {
	if c.Assistant.DirectMergeSeconds <= 0 || e.Author.Bot || e.referenceID() != "" || e.MessageType == 103 || c.groupLimit(e.GroupID, "chat") <= 0 {
		return false, nil
	}
	var candidate string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM qq_bot_jobs q WHERE app_id=$1 AND group_id=$2 AND member_id=$3
		AND conversation_sandbox=$4 AND status='queued' AND kind='event' AND autonomous_data->>'mode'='direct' AND autonomous_ready_at>clock_timestamp()
		AND NOT EXISTS(SELECT 1 FROM qq_bot_jobs j WHERE j.app_id=q.app_id AND j.group_id=q.group_id AND j.member_id=q.member_id AND j.created_at>q.created_at)
		ORDER BY created_at DESC LIMIT 1`, c.AppID, e.GroupID, e.Author.MemberID, c.Sandbox).Scan(&candidate)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !directFragment(c, e, at) {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(71427102)`); err != nil {
		return false, err
	}
	var payload, meta []byte
	var messageID string
	err = tx.QueryRowContext(ctx, `SELECT payload,autonomous_data,message_id FROM qq_bot_jobs q WHERE id=$1 AND status='queued' AND kind='event'
		AND autonomous_ready_at>clock_timestamp() AND autonomous_data->>'mode'='direct'
		AND NOT EXISTS(SELECT 1 FROM qq_bot_jobs j WHERE j.app_id=q.app_id AND j.group_id=q.group_id AND j.member_id=q.member_id AND j.created_at>q.created_at)
		FOR UPDATE`, candidate).Scan(&payload, &meta, &messageID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if messageID == e.ID {
		return true, nil
	}
	var first Event
	var data AutonomousExecution
	if json.Unmarshal(payload, &first) != nil || json.Unmarshal(meta, &data) != nil || data.BatchMessages >= maxAutonomousBatch {
		return false, nil
	}
	merged, ok := mergeDirectFragments(c, first, e)
	if !ok {
		return false, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO qq_bot_autonomous_seen(app_id,group_id,message_id,member_id,job_id)
		SELECT $1,$2,$3,$4,$5 WHERE NOT EXISTS(SELECT 1 FROM qq_bot_jobs WHERE app_id=$1 AND event_key=$6)
		ON CONFLICT DO NOTHING`, c.AppID, e.GroupID, e.ID, e.Author.MemberID, candidate, groupAtMessageCreate+":"+e.ID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	data.BatchMessages++
	data.MergedHistoryIDs = append(data.MergedHistoryIDs, groupHistoryID(c.AppID, e.GroupID, e.ID))
	body, err := json.Marshal(merged)
	if err != nil {
		return false, err
	}
	metadata, err := json.Marshal(data)
	if err != nil {
		return false, err
	}
	_, preview := groupMemberHint(merged, c.CustomCommands...)
	_, err = tx.ExecContext(ctx, `UPDATE qq_bot_jobs SET payload=$2,autonomous_data=$3,message_preview=$4 WHERE id=$1`, candidate, string(body), string(metadata), preview)
	if err != nil {
		return false, err
	}
	if c.HistoryMessages > 0 {
		text := strings.TrimSpace(mentionPrefix.ReplaceAllString(merged.Content, ""))
		if len(merged.Attachments) > 0 {
			text += "\n（附图仅供本次使用。）"
		}
		entry := groupUserMessage(c, merged, Message{Content: limitText(text, 1100)})
		_, err = tx.ExecContext(ctx, `UPDATE qq_bot_group_messages SET content=$4 WHERE app_id=$1 AND group_id=$2 AND message_key=$3 AND member_id=$5`, c.AppID, e.GroupID, "user:"+first.ID, entry.Content, e.Author.MemberID)
		if err != nil {
			return false, err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM qq_bot_group_messages WHERE app_id=$1 AND group_id=$2 AND message_key=$3 AND member_id=$4`, c.AppID, e.GroupID, "user:"+e.ID, e.Author.MemberID)
		if err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
