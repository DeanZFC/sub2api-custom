package qqbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

func (current Config) petAvailable(original Config, group string) bool {
	return current.Enabled && current.AppID == original.AppID && current.Sandbox == original.Sandbox && current.allows(group) && !current.groupPolicy(group).DisablePet
}

func (scene petScene) portrait() ([]byte, error) {
	if len(scene.look) > 0 {
		return scene.look, nil
	}
	if len(scene.state.Outfit) == 0 {
		return scene.base, nil
	}
	return petPortrait(scene.base, scene.state.Outfit, scene.profile.Fit)
}

func (scene petScene) outfit() string {
	if scene.lookLabel != "" {
		return scene.lookLabel
	}
	var items []string
	for _, slot := range petSlots {
		if name := scene.state.Outfit[slot]; name != "" {
			items = append(items, name)
		}
	}
	if len(items) > 0 {
		return strings.Join(items, "、")
	}
	return "基础造型"
}

func (scene petScene) resolve(cmd petCommand) petCommand {
	if cmd.verb == "聊天" {
		if _, exists := scene.state.Skills[cmd.arg]; exists {
			return petCommand{"表演", cmd.arg}
		}
		for _, trick := range scene.state.Tricks {
			if trick.Approved && trick.Cue == cmd.arg {
				return petCommand{"表演", trick.Action}
			}
		}
	}
	return cmd
}

func (cmd petCommand) notice() string {
	switch cmd.verb {
	case "换装", "恢复原造型":
		return "换衣中…"
	case "训练":
		if cmd.arg != "" {
			return "练习中…"
		}
		return "翻训练本中…"
	case "喂食":
		return "开饭啦，等我一下…"
	case "陪玩":
		return "来啦，摸摸头…"
	case "表演":
		return "准备表演中…"
	case "回忆":
		return "让我想一想…"
	case "教口令", "赞同", "口令":
		return "翻口令本中…"
	case "食物":
		return "看看有什么好吃的…"
	default:
		return "来啦，等我一下…"
	}
}

func petTrainingMenu(state petState) (*messageKeyboard, string) {
	names := slices.Sorted(maps.Keys(state.Skills))
	buttons := []string{"训练"}
	var lines []string
	for _, name := range names {
		skill := state.Skills[name]
		verb := "训练"
		line := fmt.Sprintf("%s　%d/5 次 · %d/3 位老师", replyPlainLabel(name), skill.Count, len(skill.Teachers))
		if skill.learned() {
			verb = "表演"
			line = replyPlainLabel(name) + "　已学会"
		}
		if len(buttons) < helpQuickActions-1 {
			buttons = append(buttons, verb+" "+name)
		}
		lines = append(lines, line)
	}
	return petKeyboard(append(buttons, "查看")...), strings.Join(lines, "\n")
}

func (s *Service) sendGroupPet(ctx context.Context, c Config, j Job, arg string, clothes []Attachment) error {
	j.PetReply = true
	inspect := petCommand{verb: "查看"}
	scene, err := s.petTurn(ctx, c, j, inspect, false)
	if errors.Is(err, sql.ErrNoRows) {
		return s.send(ctx, c, j, "本群还没有群宠。管理员可以在后台「QQ 机器人 → 群管理 → 群宠」确认领养。", nil, 1)
	}
	if err != nil {
		return err
	}
	cmd := scene.resolve(parsePetCommand(arg))
	if len(clothes) > 0 {
		description := arg
		if cmd.verb == "换装" {
			description = cmd.arg
		}
		cmd = petCommand{"换装", description}
	}
	notice := j
	notice.TransientReply = true
	short, cancel := context.WithTimeout(ctx, 3*time.Second)
	_ = s.send(short, c, notice, cmd.notice(), nil, 1)
	cancel()

	photo, err := scene.portrait()
	if err != nil {
		return err
	}
	keyboard := petHomeKeyboard()
	switch cmd.verb {
	case "查看":
		scene.reply = "我在这儿！"
		_, skills := petTrainingMenu(scene.state)
		if skills != "" {
			scene.reply += "\n\n▍训练记录\n" + skills
		}
	case "训练", "喂食", "陪玩", "表演", "换装", "恢复原造型":
		photo, err = s.petAction(ctx, c, j, cmd, clothes, &scene, photo)
		if err != nil {
			return err
		}
		if cmd.verb == "训练" {
			var skills string
			keyboard, skills = petTrainingMenu(scene.state)
			if cmd.arg == "" && skills != "" {
				scene.reply += "\n\n▍训练记录\n" + skills
			}
		}
	case "教口令", "赞同":
		scene, err = s.petTurn(ctx, c, j, cmd, true)
		if err != nil {
			return err
		}
		fallthrough
	case "口令":
		if scene.reply == "" {
			scene.reply = "给学会的动作起个口令，例如「群宠 教口令 开工啦 握手」。"
		}
		var buttons []string
		for _, trick := range scene.state.Tricks {
			if trick.Approved {
				buttons = append(buttons, trick.Cue)
			} else {
				buttons = append(buttons, "赞同 "+trick.Cue)
			}
		}
		keyboard = petKeyboard(append(buttons, "训练", "查看")...)
	case "食物":
		foods := []string{"小鱼干", "草莓", "胡萝卜"}
		if fav := scene.profile.Food; fav != "" && !slices.Contains(foods, fav) {
			foods = append(foods, fav)
		}
		var buttons []string
		for _, food := range foods {
			buttons = append(buttons, "喂食 "+food)
		}
		scene.reply = "今天喂点什么？这些食物可以直接投喂。"
		if scene.profile.Food != "" {
			scene.reply += " 我最爱" + replyPlainLabel(scene.profile.Food) + "。"
		}
		keyboard = petKeyboard(append(buttons, "查看")...)
	case "回忆":
		var lines []string
		for _, memory := range scene.state.Memories {
			lines = append(lines, strings.ReplaceAll(memory, " 群衣柜解锁了纪念领结！", ""))
		}
		scene.reply = strings.Join(lines, "\n")
	case "聊天":
		scene.reply = "我在呢！陪我玩一会儿吧。"
		if len([]rune(cmd.arg)) <= 1500 && !c.ChatDisabled && c.groupLimit(j.GroupID, "chat") > 0 && c.APIKey != "" {
			if reserveErr := s.reserveUsage(ctx, c, j, "chat"); reserveErr == nil {
				persona := fmt.Sprintf("你是 QQ 群宠物%s。性格：%s。%s。简短地以角色口吻回应。喂食、换装、训练由下方按钮完成。", scene.profile.Name, scene.profile.Personality, scene.state.summary())
				text, in, out, modelErr := s.chat(ctx, c, []Message{{Role: "system", Content: persona}, {Role: "user", Content: cmd.arg}})
				if modelErr == nil && strings.TrimSpace(text) != "" {
					scene.reply = replyPlainLabel(limitText(text, 320))
				}
				if _, e := s.db.ExecContext(ctx, `UPDATE qq_bot_jobs SET input_tokens=$2,output_tokens=$3,result_text=$4 WHERE id=$1`, j.ID, in, out, scene.reply); e != nil {
					return e
				}
			}
		}
	}
	text := fmt.Sprintf("**群宠：%s**\n%s\n\n▍当前状态\n饱食 %d/100　·　心情 %d/100\n与你的亲密度 %d\n穿搭：%s", scene.profile.Name, scene.reply, scene.state.Full, scene.state.Mood, scene.bond, replyPlainLabel(scene.outfit()))
	err = s.sendFormattedWithKeyboard(ctx, c, j, text, photo, 2, keyboard)
	var rejected *qqRequestError
	switch {
	case errors.As(err, &rejected) && rejected.Code == 40035007:
		return s.sendFormattedWithKeyboard(ctx, c, j, text+"\nQQ 素材库已满，这张新图暂时无法发送。", nil, 2, keyboard)
	case errors.Is(err, errGroupImageUpload):
		return s.sendFormattedWithKeyboard(ctx, c, j, text+"\n图片上传失败，可以点「查看」再试。", nil, 2, keyboard)
	case errors.As(err, &rejected) && rejected.StatusCode >= 400 && rejected.StatusCode < 500:
		return s.sendFormattedWithKeyboard(ctx, c, j, text+"\nQQ 暂未接收图文，可以点「查看」再试。", nil, 3, keyboard)
	default:
		return err
	}
}

// A short database lease serializes image edits across workers and instances.
// The actual model request runs outside a transaction, so menus remain available.
func (s *Service) petAction(ctx context.Context, c Config, j Job, cmd petCommand, clothes []Attachment, scene *petScene, current []byte) ([]byte, error) {
	if cmd.verb == "训练" && cmd.arg == "" {
		scene.reply = "想学什么动作？发「群宠 训练 双手在头顶比心」，其他群友可以接着教。"
		return current, nil
	}
	if cmd.verb == "换装" && cmd.arg == "" && len(clothes) == 0 {
		scene.reply = "直接发一张衣物图，或告诉我想穿什么，例如「换一件蓝色连帽衫」。发「群宠 恢复原造型」可换回原来的搭配。"
		return current, nil
	}
	if len(clothes) > 1 || len([]rune(cmd.arg)) > 400 {
		scene.reply = "一次可以发一张衣物图，描述最多 400 字。"
		return current, nil
	}
	res, err := s.db.ExecContext(ctx, claimPetLeaseSQL, c.AppID, c.Sandbox, j.GroupID, j.ID)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		scene.reply = "上一张图还在生成，过一会儿再试吧。"
		return current, nil
	}
	defer s.releasePetLease(ctx, c.AppID, c.Sandbox, j.GroupID, j.ID)

	// Refresh after acquiring the lease in case another outfit just finished.
	fresh, err := s.petTurn(ctx, c, j, petCommand{verb: "查看"}, false)
	if err != nil {
		return nil, err
	}
	*scene = fresh
	current, err = scene.portrait()
	if err != nil {
		return nil, err
	}
	if cmd.verb == "恢复原造型" {
		return s.savePetLook(ctx, c, j, scene, nil, "")
	}
	var instruction string
	switch cmd.verb {
	case "训练", "喂食", "陪玩":
		care := cmd.verb == "喂食" || cmd.verb == "陪玩"
		trial, err := s.petTurn(ctx, c, j, cmd, care)
		if err != nil {
			return nil, err
		}
		if !trial.changed {
			scene.reply = trial.reply
			return current, nil
		}
		if care {
			*scene = trial
		}
		instruction = "画出正在" + cmd.verb + "的瞬间，保留当前穿搭。"
		switch cmd.verb {
		case "陪玩":
			instruction += "群友的手正在轻轻摸主角的头。"
		case "喂食":
			food := cmd.arg
			if food == "" {
				food = "小鱼干"
			}
			instruction += "主角正在吃" + food + "。"
		case "训练":
			instruction += "练习的动作是：" + cmd.arg
		}
	case "表演":
		if !scene.state.Skills[cmd.arg].learned() {
			scene.reply = "我还没学会这个动作，一起来训练吧！"
			return current, nil
		}
		instruction = "保留穿搭，画出正在表演这个动作的一瞬间：" + cmd.arg
	case "换装":
		instruction = "给主角换装，正面全身展示，保留没有要求更换的穿搭。"
		if len(clothes) == 1 {
			instruction += "第二张图只作服饰参考，按同款、颜色和细节给第一张图的主角穿上。"
		}
		instruction += "群友的穿搭要求：" + cmd.arg
	}
	source, err := inputImageDataURL(current)
	if err != nil {
		return nil, err
	}
	sources := []string{source}
	if len(clothes) > 0 {
		if clothes[0].Size > 10<<20 {
			scene.reply = "衣物图超过 10 MB，请压缩后重发。"
			return current, nil
		}
		url := clothes[0].URL
		if strings.HasPrefix(url, "//") {
			url = "https:" + url
		}
		data, e := s.imageDownload(ctx, url)
		if e == nil {
			source, e = inputImageDataURL(data)
		}
		if e != nil {
			scene.reply = "衣物图读取失败，请重新发送图片。"
			return current, nil
		}
		sources = append(sources, source)
	}
	if err = s.reserveUsage(ctx, c, j, "image"); err != nil {
		scene.reply = strings.TrimSpace(scene.reply + "\n这次无法生成新图。")
		if errors.Is(err, errUsageLimit) || errors.Is(err, errUsageCooldown) || errors.Is(err, errFeatureUnavailable) {
			scene.reply += " " + err.Error()
		}
		return current, nil
	}
	c.ImageSize = "1024x1024"
	c.ImageOutputFormat = ""
	result, err := s.editImage(ctx, c, "第一张图是当前群宠的完整形象。保留同一主角的身份、身体比例、脸、画风和背景。只输出一张全身图，无文字或边框。\n"+instruction, sources...)
	if err == nil && generatedImageType(result) == "image/gif" {
		result, err = normalizeImage(result)
	}
	if err != nil {
		scene.reply = strings.TrimSpace(scene.reply + "\n这次没有生成新图，图中是当前形象。")
		return current, nil
	}
	if cmd.verb == "换装" {
		label := cmd.arg
		if label == "" {
			label = "群友提供的衣物"
		}
		return s.savePetLook(ctx, c, j, scene, result, label)
	}
	if cmd.verb == "表演" {
		scene.reply = "看我的「" + replyPlainLabel(cmd.arg) + "」！"
		return result, nil
	}
	if cmd.verb != "训练" {
		return result, nil
	}
	completed, err := s.petTurn(ctx, c, j, cmd, true)
	if err != nil {
		return nil, err
	}
	*scene = completed
	return result, nil
}

func (s *Service) savePetLook(ctx context.Context, c Config, j Job, scene *petScene, portrait []byte, label string) ([]byte, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	cfg, err := s.lockConfig(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !cfg.petAvailable(c, j.GroupID) {
		return nil, ErrDisabled
	}
	res, err := tx.ExecContext(ctx, `UPDATE qq_bot_group_pets SET outfit_portrait=$4,outfit_label=$5,look_version=look_version+1,
           state=CASE WHEN $4::bytea IS NULL THEN jsonb_set(state,'{Outfit}','{}') ELSE state END
        WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND adopted AND look_version=$6`, c.AppID, c.Sandbox, j.GroupID, portrait, label, scene.version)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errors.New("群宠形象已更新，请重新查看")
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	scene.look, scene.lookLabel = portrait, label
	scene.reply = "换好啦，看看我的新造型！"
	if len(portrait) == 0 {
		scene.reply = "换回原来的搭配啦。"
		scene.state.Outfit = nil
	}
	return scene.portrait()
}
