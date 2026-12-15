package qqbot

import (
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

// The model can propose a shortcut. It cannot provide free-form command text,
// supply an identity, call a handler or authorize any change. QQ only fills a
// new message, which must pass through the normal signed-event dispatcher.
const assistantSuggestName = "suggest_qq_command"
const assistantSuggestInstructions = "对当前用户明确要求办理的签到、抽奖、充值、转账、绑定、群宠照料等，可用 suggest_qq_command 提供指令供本人核对后发送。它只提供建议，绝没有执行任何操作。关于规则、解释、否定、假设、转述或他人的请求不提供操作按钮。查询本人数据直接用查询工具。"

func assistantSuggestTool(protocol string) map[string]any {
	return wrapChatImageTool(protocol, map[string]any{
		"name": assistantSuggestName, "description": "仅在当前用户明确要求操作时提供一条待用户确认的指令。禁止执行或承诺已执行。", "strict": true,
		"parameters": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"checkin", "lottery", "recharge", "transfer", "bind", "pet_feed", "pet_play", "usage_records"}},
				"count":  map[string]any{"type": "integer", "minimum": 0, "maximum": 10, "description": "只有抽奖时可填用户明确指定的次数，未指定或其他用途固定为 0。"},
			}, "required": []string{"action", "count"},
		},
	})
}

func assistantSuggestion(raw string) (assistantRoute, error) {
	var args struct {
		Action string `json:"action"`
		Count  *int   `json:"count"`
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	bad := errors.New("指令建议不正确")
	var extra any
	if decoder.Decode(&args) != nil || decoder.Decode(&extra) != io.EOF || args.Count == nil || *args.Count < 0 || *args.Count > 10 || args.Action != "lottery" && *args.Count != 0 {
		return assistantRoute{}, bad
	}
	name := map[string]string{"checkin": "签到", "lottery": "抽奖", "recharge": "充值", "transfer": "帮助 转账", "bind": "教程 绑定", "pet_feed": "群宠 喂食", "pet_play": "群宠 陪玩", "usage_records": "使用记录"}[args.Action]
	if name == "" {
		return assistantRoute{}, bad
	}
	if args.Action == "lottery" {
		name += " " + strconv.Itoa(max(1, *args.Count))
	}
	if args.Action == "bind" {
		return assistantRoute{answer: bindingSteps}, nil
	}
	return assistantRoute{answer: "还没有执行操作。请核对后发送「" + name + "」。", confirm: name}, nil
}
