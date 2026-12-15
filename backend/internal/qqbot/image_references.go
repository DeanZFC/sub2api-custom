package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

const maxIncomingImageMessages = 100

func quotedImageAttachments(e Event) []Attachment {
	var attachments []Attachment
	remaining := 32
	var visit func([]MessageElement, int, bool)
	visit = func(elements []MessageElement, depth int, quoted bool) {
		if depth > 4 {
			return
		}
		for _, element := range elements {
			if remaining == 0 {
				return
			}
			remaining--
			isQuote := quoted || element.MessageType == 103
			if isQuote {
				attachments = append(attachments, element.Attachments...)
			}
			visit(element.MsgElements, depth+1, isQuote)
		}
	}
	visit(e.MsgElements, 0, e.MessageType == 103)
	return imageAttachments(attachments)
}

// Only this message's own attachments belong to its ID. A nested quote must
// never overwrite the identity of the picture being quoted.
func ownImageAttachments(e Event) []Attachment {
	attachments := append([]Attachment(nil), e.Attachments...)
	remaining := 32
	var visit func([]MessageElement, int)
	visit = func(elements []MessageElement, depth int) {
		if depth > 4 {
			return
		}
		for _, element := range elements {
			if remaining == 0 {
				return
			}
			remaining--
			if element.MessageType == 103 {
				continue
			}
			attachments = append(attachments, element.Attachments...)
			visit(element.MsgElements, depth+1)
		}
	}
	if e.MessageType != 103 {
		visit(e.MsgElements, 0)
	}
	return imageAttachments(attachments)
}

func (s *Service) rememberIncomingImages(ctx context.Context, c Config, e Event) error {
	if !c.ImageEnabled || s.db == nil || e.Author.Bot {
		return nil
	}
	if cmd, _ := command(e.Content, c.CustomCommands...); cmd != "" {
		return nil
	}
	images := ownImageAttachments(e)
	if len(images) == 0 || len(images) > maxInputImages {
		return nil
	}
	for i := range images {
		if strings.HasPrefix(images[i].URL, "//") {
			images[i].URL = "https:" + images[i].URL
		}
		u, err := url.Parse(images[i].URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(images[i].URL) > 4096 || len(images[i].ContentType) > 128 || images[i].Size > 10<<20 {
			return nil
		}
	}
	raw, err := json.Marshal(images)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,292))`, c.AppID+":"+e.GroupID); err != nil {
		return err
	}
	// Duplicate events never extend the retention window.
	if _, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_incoming_images(app_id,group_id,message_id,ref_idx,attachments,conversation_sandbox)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(app_id,group_id,message_id) DO UPDATE
 SET ref_idx=CASE WHEN qq_bot_incoming_images.ref_idx='' THEN EXCLUDED.ref_idx ELSE qq_bot_incoming_images.ref_idx END
 WHERE qq_bot_incoming_images.conversation_sandbox=EXCLUDED.conversation_sandbox`, c.AppID, e.GroupID, e.ID, e.MessageScene.value("msg_idx"), string(raw), c.Sandbox); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM qq_bot_incoming_images WHERE app_id=$1 AND group_id=$2 AND
 (created_at<NOW()-INTERVAL '24 hours' OR message_id IN
 (SELECT message_id FROM qq_bot_incoming_images WHERE app_id=$1 AND group_id=$2 ORDER BY created_at DESC,message_id DESC OFFSET $3))`, c.AppID, e.GroupID, maxIncomingImageMessages); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) referencedImageSources(ctx context.Context, c Config, e Event, ref *botMessageReference) ([]byte, []Attachment, error) {
	if s.db == nil || e.referenceID() == "" {
		return nil, nil, nil
	}
	if ref != nil {
		if !ref.Image || ref.ImageJobID == "" {
			return nil, nil, nil
		}
		var data []byte
		err := s.db.QueryRowContext(ctx, `SELECT result_image FROM qq_bot_jobs
 WHERE id=$1 AND app_id=$2 AND group_id=$3 AND created_at>NOW()-INTERVAL '24 hours'
 AND (conversation_sandbox IS NULL OR conversation_sandbox=$4)`, ref.ImageJobID, c.AppID, e.GroupID, c.Sandbox).Scan(&data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil
		}
		if err != nil {
			return nil, nil, errors.New("引用图片读取失败，请重新发送原图。")
		}
		return data, nil, nil
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT attachments FROM qq_bot_incoming_images
 WHERE app_id=$1 AND group_id=$2 AND (message_id=$3 OR ref_idx=$3)
 AND (conversation_sandbox IS NULL OR conversation_sandbox=$4)
 AND created_at>NOW()-INTERVAL '24 hours' ORDER BY created_at DESC LIMIT 1`, c.AppID, e.GroupID, e.referenceID(), c.Sandbox).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, errors.New("引用图片读取失败，请重新发送原图。")
	}
	var images []Attachment
	if json.Unmarshal(raw, &images) != nil || len(images) > maxInputImages {
		return nil, nil, errors.New("引用图片记录无效，请重新发送原图。")
	}
	return nil, images, nil
}

// Explicit edits can reuse only this member's immediately preceding delivered
// generation. Quotes and attachments take precedence, and an unrelated exchange
// breaks the chain. The normal intent review and second image quota still apply.
func imageEditFollowup(text string) bool {
	t := normalizeGuideText(text)
	if len([]rune(t)) > 180 || containsWord(t, []string{"怎么", "如何", "教程", "不要", "别改", "代码", "css", "html", "提示词", "文案", "举例"}) {
		return false
	}
	return containsWord(t, []string{"换成", "换为", "改成", "改为", "调整", "去掉", "去除", "改一下", "换个", "改个", "加上", "移除", "抠图"}) && containsWord(t, []string{"背景", "底色", "这张", "上张", "上一张", "刚才的图", "刚才那张", "图里", "图片", "头像", "画面", "海报", "原图", "照片"})
}
func (s *Service) withLastAssistantImage(ctx context.Context, c Config, j Job, input Message) (Message, error) {
	if s.db == nil || j.MemberID == "" || j.AppID != c.AppID || j.CreatedAt.IsZero() || len(input.Images) > 0 {
		return input, nil
	}
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT CASE WHEN kind='image' AND status='completed' THEN result_image END
 FROM qq_bot_jobs WHERE app_id=$1 AND group_id=$2 AND member_id=$3 AND id<>$4
 AND event_type IN ('GROUP_AT_MESSAGE_CREATE','GROUP_MESSAGE_CREATE','INTERACTION_CREATE')
 AND created_at<=$5 AND created_at>$5::timestamptz-INTERVAL '10 minutes'
 AND (conversation_sandbox IS NULL OR conversation_sandbox=$6)
 ORDER BY created_at DESC,id DESC LIMIT 1`, c.AppID, j.GroupID, j.MemberID, j.ID, j.CreatedAt, c.Sandbox).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(data) == 0) {
		return input, nil
	}
	if err != nil {
		return input, errors.New("上一张图片读取失败，请重新发送原图。")
	}
	source, err := inputImageDataURL(data)
	if err != nil {
		return input, err
	}
	input.Images = []string{source}
	input.Content += "\n【图片顺序】第 1 张是刚才为当前提问者在本群生成的图片。需要修改时只允许编辑这张原图。"
	return input, nil
}
