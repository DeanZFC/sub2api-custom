package qqbot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

// QQ rejects a passive private reply when the account cannot receive it. These
// codes are safe to translate into guidance because no personal data is sent.
const (
	qqCodeNoFriend     = 40054004
	qqCodeFriendCheck  = 40054006
	qqCodeUserRefused  = 40054013
	qqCodeNoPermission = 40034105
)

// privateReply answers the author of the current group message in a private
// chat. QQ allows this within 60 minutes of the group message when the user is
// the bot's friend; the private reply and in-group replies share the same
// msg_id budget, so callers must pass distinct, increasing msg_seq values.
func (s *Service) privateReply(ctx context.Context, c Config, j Job, text string, seq int) error {
	body := map[string]any{
		"msg_type": 2,
		"markdown": map[string]string{"content": normalizeReplyLineBreaks(text)},
		"msg_id":   j.MessageID,
		"msg_seq":  seq,
	}
	_, err := s.qqRequestMethod(ctx, c, http.MethodPost, "/v2/users/"+url.PathEscape(j.MemberID)+"/messages", body)
	return err
}

// Private media is uploaded to the author's user endpoint, never a group or
// public URL. Do not retain file_info, report content or image bytes in history.
func (s *Service) privateImageReply(ctx context.Context, c Config, j Job, png []byte, seq int) error {
	if j.MemberID == "" || j.MessageID == "" || len(png) == 0 || len(png) > 2<<20 {
		return errors.New("无法私发图片")
	}
	base := "/v2/users/" + url.PathEscape(j.MemberID)
	raw, err := s.qqRequest(ctx, c, base+"/files", map[string]any{
		"file_type": 1, "file_name": "usage.png", "file_data": base64.StdEncoding.EncodeToString(png), "srv_send_msg": false,
	})
	if err != nil {
		return err
	}
	var uploaded struct {
		FileInfo string `json:"file_info"`
	}
	if json.Unmarshal(raw, &uploaded) != nil || uploaded.FileInfo == "" {
		return errors.New("私发图片上传失败")
	}
	_, err = s.qqRequest(ctx, c, base+"/messages", map[string]any{
		"msg_type": 7, "media": map[string]string{"file_info": uploaded.FileInfo}, "msg_id": j.MessageID, "msg_seq": seq,
	})
	return err
}

func privateReplyHint(err error) string {
	var qe *qqRequestError
	if !errors.As(err, &qe) {
		return "私发失败，请稍后重试。"
	}
	switch qe.Code {
	case qqCodeNoFriend, qqCodeFriendCheck, qqCodeNoPermission:
		return "需要先添加机器人为好友才能私发。添加后重新发送指令即可。"
	case qqCodeUserRefused:
		return "你已关闭机器人私信，请在 QQ 隐私设置中允许后重试。"
	}
	return "私发失败，请稍后重试。"
}

// sendPrivateAnswer delivers a query result in a private message and leaves
// only a hint in the group. Personal data never falls back to the group, even
// when the private send fails.
func (s *Service) sendPrivateAnswer(ctx context.Context, c Config, j Job, text string) error {
	if j.MemberID == "" || j.MessageID == "" {
		return s.send(ctx, c, j, "当前场景无法私发，请在群里 @我 后重试。", nil, 1)
	}
	if err := s.privateReply(ctx, c, j, text, 1); err != nil {
		return s.send(ctx, c, j, privateReplyHint(err), nil, 2)
	}
	return s.send(ctx, c, j, "已私发，请在 QQ 私聊中查看。", nil, 2)
}
