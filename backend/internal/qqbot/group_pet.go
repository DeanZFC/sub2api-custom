package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var petSlots = []string{"上衣", "裤子", "鞋子", "配饰"}
var petSkills = []string{"握手", "转圈", "捡球"}

type petSkill struct {
	Count    int
	Teachers []string
}

func (p petSkill) learned() bool { return p.Count >= 5 && len(p.Teachers) >= 3 }

type petTrick struct {
	Cue      string
	Action   string
	Teacher  string
	Approved bool
}

type petState struct {
	Full, Mood int
	Last       time.Time
	Outfit     map[string]string
	Skills     map[string]petSkill
	Memories   []string
	Tricks     []petTrick
}

func newPetState(now time.Time) petState {
	return petState{Full: 55, Mood: 70, Last: now, Outfit: map[string]string{}, Skills: map[string]petSkill{}, Memories: []string{"第一次来到群里，和大家见面了。"}}
}
func (s *petState) decay(now time.Time) {
	hours := int(now.Sub(s.Last) / time.Hour)
	if hours > 0 {
		s.Full = max(0, s.Full-2*hours)
		s.Mood = max(20, s.Mood-hours)
		s.Last = s.Last.Add(time.Duration(hours) * time.Hour)
	}
}
func (s petState) summary() string {
	return fmt.Sprintf("饱食 %d/100　·　心情 %d/100", s.Full, s.Mood)
}

func petCall(text, name, alias string) (string, bool) {
	text = strings.TrimSpace(text)
	names := []string{name, alias}
	if len(alias) > len(name) {
		names[0], names[1] = alias, name
	}
	for _, n := range names {
		if n == "" {
			continue
		}
		rest, ok := strings.CutPrefix(text, n)
		if !ok {
			continue
		}
		if rest == "" {
			return "", true
		}
		first, _ := utf8.DecodeRuneInString(rest)
		if parsePetCommand(rest).verb != "聊天" {
			return rest, true
		}
		if unicode.IsSpace(first) || strings.ContainsRune("，,！!。？?：:、～~", first) {
			return strings.Trim(rest, " \t\n\r，,！!。？?：:、～~"), true
		}
	}
	return "", false
}

// Recognize only the sender's own text before the ordinary ambient-chat path.
func (s *Service) petInvocation(ctx context.Context, c Config, e Event) (string, bool, error) {
	if e.Author.Bot || !c.Enabled || !c.allows(e.GroupID) || e.Author.MemberID == "" || s.db == nil {
		return "", false, nil
	}
	text := strings.TrimSpace(mentionPrefix.ReplaceAllString(strings.TrimSpace(e.Content), ""))
	if text == "" && e.MessageType != 103 {
		for _, part := range e.MsgElements {
			if part.MessageType != 103 && len(part.MsgElements) == 0 && strings.TrimSpace(part.Content) != "" {
				text = strings.TrimSpace(part.Content)
				break
			}
		}
	}
	if text == "" || e.MessageType == 103 {
		return "", false, nil
	}
	if cmd, _ := command(text, c.CustomCommands...); cmd != "" {
		return "", false, nil
	}
	var name, alias string
	err := s.db.QueryRowContext(ctx, `SELECT profile->>'name',COALESCE(profile->>'alias','') FROM qq_bot_group_pets WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND adopted`, c.AppID, c.Sandbox, e.GroupID).Scan(&name, &alias)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	arg, ok := petCall(text, name, alias)
	return arg, ok, nil
}

type petCommand struct{ verb, arg string }

func parsePetCommand(text string) petCommand {
	text = strings.Trim(strings.TrimSpace(text), "。！？!?")
	for _, pair := range []struct{ prefix, verb string }{
		{"给你一条", "喂食"}, {"给你一颗", "喂食"}, {"给你一块", "喂食"}, {"给你", "喂食"}, {"喂食", "喂食"},
		{"教口令", "教口令"}, {"赞同", "赞同"}, {"来练", "训练"}, {"训练", "训练"}, {"教", "训练"}, {"换上", "换上"}, {"脱下", "脱下"}, {"衣柜", "衣柜"},
	} {
		if rest, ok := strings.CutPrefix(text, pair.prefix); ok {
			return petCommand{pair.verb, strings.TrimSpace(rest)}
		}
	}
	switch text {
	case "", "查看", "看看", "让我看看你", "让我看看你现在的样子", "状态", "吃饱了吗", "今天开心吗", "在吗":
		return petCommand{verb: "查看"}
	case "摸摸", "摸摸头", "陪玩", "玩耍", "一起玩":
		return petCommand{verb: "陪玩"}
	case "回忆", "口令", "食物":
		return petCommand{verb: text}
	}
	if slices.Contains(petSkills, text) {
		return petCommand{"表演", text}
	}
	return petCommand{"聊天", text}
}
func petKeyboard(commands ...string) *messageKeyboard {
	var buttons []keyboardButton
	for _, arg := range commands {
		label := arg
		for _, prefix := range []string{"衣柜 ", "换上 ", "训练 "} {
			label = strings.TrimPrefix(label, prefix)
		}
		cmd := strings.TrimSpace("群宠 " + arg)
		buttons = append(buttons, helpCommandButton(label, "pet:"+arg, cmd))
	}
	return helpKeyboard(buttons)
}

func petHomeKeyboard() *messageKeyboard {
	return petKeyboard("查看", "喂食", "摸摸头", "训练", "衣柜", "回忆", "口令", "食物")
}
func availableGarments(s petState, slot string) []garment {
	var out []garment
	for _, g := range petWardrobe {
		if g.Name == "纪念领结" && !s.Skills["握手"].learned() {
			continue
		}
		if slot == "" || slot == g.Slot {
			out = append(out, g)
		}
	}
	return out
}

func petMutation(p PetProfile, s *petState, cmd petCommand, member string) (string, bool) {
	switch cmd.verb {
	case "教口令":
		fields := strings.Fields(cmd.arg)
		if len(fields) != 2 || !petNamePattern.MatchString(fields[0]) || parsePetCommand(fields[0]).verb != "聊天" || !slices.Contains(petSkills, fields[1]) {
			return "用法：群宠 教口令 开工啦 握手。可选动作：握手、转圈、捡球。", false
		}
		if !s.Skills[fields[1]].learned() {
			return "先在「训练」里教会这个动作，再给它起口令吧。", false
		}
		for _, trick := range s.Tricks {
			if trick.Cue == fields[0] {
				return "已经有人教过这个口令了。", false
			}
		}
		if len(s.Tricks) >= 6 {
			return "本群已记录 6 个口令，管理员可在群宠后台移除旧口令。", false
		}
		s.Tricks = append(s.Tricks, petTrick{Cue: fields[0], Action: fields[1], Teacher: member})
		return "记住啦！再请一位群友赞同「" + fields[0] + "」，就可以喊它来表演" + fields[1] + "。", true
	case "赞同":
		for i, trick := range s.Tricks {
			if trick.Cue != cmd.arg {
				continue
			}
			if trick.Approved {
				return "已经学会这个口令啦！", false
			}
			if trick.Teacher == member {
				return "请另一位群友来赞同这个口令吧。", false
			}
			s.Tricks[i].Approved = true
			return "学会啦！以后喊「" + p.Name + "，" + trick.Cue + "」，我就表演" + trick.Action + "。", true
		}
		return "没有这个待学习的口令。", false
	case "喂食":
		if s.Full >= 95 {
			return "肚子已经圆滚滚啦，把这份留到下顿吧。", false
		}
		food := cmd.arg
		if food == "" {
			food = "小鱼干"
		}
		if len([]rune(food)) > 20 {
			return "每次可以喂一种食物，食物名最多 20 字。", false
		}
		s.Full = min(100, s.Full+15)
		if p.Food != "" && food == p.Food {
			s.Mood = min(100, s.Mood+8)
			return "是我最爱的" + replyPlainLabel(food) + "！连最后一口都舍不得吞。", true
		}
		return "啊呜！吃掉了" + replyPlainLabel(food) + "。", true
	case "陪玩":
		s.Mood = min(100, s.Mood+8)
		return "凑过来蹭了蹭你的手，又绕着你跑了一圈。", true
	case "训练":
		if !slices.Contains(petSkills, cmd.arg) {
			return "选一个动作，大家一起教我吧。", false
		}
		skill := s.Skills[cmd.arg]
		if skill.learned() {
			return "这个动作我已经学会啦，喊「" + p.Name + "，" + cmd.arg + "」就能表演。", false
		}
		skill.Count = min(5, skill.Count+1)
		if len(skill.Teachers) < 3 && !slices.Contains(skill.Teachers, member) {
			skill.Teachers = append(skill.Teachers, member)
		}
		s.Skills[cmd.arg] = skill
		if skill.learned() {
			memory := "在群友们的帮助下学会了" + cmd.arg + "。"
			if cmd.arg == "握手" {
				memory += " 群衣柜解锁了纪念领结！"
			}
			s.Memories = append(s.Memories, memory)
			return memory, true
		}
		return fmt.Sprintf("一起练习%s：已练 %d/5 次，已有 %d/3 位老师。", cmd.arg, skill.Count, len(skill.Teachers)), true
	case "换上":
		names := strings.Fields(cmd.arg)
		if len(names) == 0 {
			return "在衣柜里挑一件吧。", false
		}
		selected := map[string]string{}
		for _, name := range names {
			found := false
			for _, g := range availableGarments(*s, "") {
				if g.Name == name {
					if _, exists := selected[g.Slot]; exists {
						return "每个部位一次只能穿一件。", false
					}
					selected[g.Slot] = name
					found = true
					break
				}
			}
			if !found {
				return "衣柜里还没有这件，请从衣柜选已解锁的单品。", false
			}
		}
		for slot, name := range selected {
			s.Outfit[slot] = name
		}
		return "换好啦！今天穿" + strings.Join(names, "、") + "。", true
	case "脱下":
		if _, ok := s.Outfit[cmd.arg]; !ok {
			return "这个部位目前穿的是基础造型。", false
		}
		delete(s.Outfit, cmd.arg)
		return "已脱下" + cmd.arg + "。", true
	}
	return "", false
}

type petScene struct {
	profile PetProfile
	state   petState
	base    []byte
	reply   string
	bond    int
}

func (s *Service) petTurn(ctx context.Context, c Config, j Job, cmd petCommand) (petScene, error) {
	var scene petScene
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return scene, err
	}
	defer tx.Rollback()
	var profile, state []byte
	query := `SELECT profile,state,CASE WHEN $4 THEN portrait END FROM qq_bot_group_pets WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND adopted`
	mutates := false
	switch cmd.verb {
	case "喂食", "陪玩", "换上", "脱下", "训练", "教口令", "赞同":
		mutates = true
		query += " FOR UPDATE"
	}
	needsPortrait := cmd.verb == "查看" || cmd.verb == "换上" || cmd.verb == "脱下"
	err = tx.QueryRowContext(ctx, query, c.AppID, c.Sandbox, j.GroupID, needsPortrait).Scan(&profile, &state, &scene.base)
	if err != nil {
		return scene, err
	}
	if err = json.Unmarshal(profile, &scene.profile); err != nil {
		return scene, err
	}
	if err = json.Unmarshal(state, &scene.state); err != nil {
		return scene, err
	}
	now := time.Now()
	scene.state.decay(now)
	// The pet row serializes simultaneous group actions. Keep action receipts
	// for the same lifetime as their durable, deduplicated QQ jobs.
	if mutates {
		var recent bool
		action := cmd.verb
		if cmd.verb == "训练" {
			action += " " + cmd.arg
		}
		err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT reply FROM qq_bot_pet_actions WHERE job_id=$1),''),
			EXISTS(SELECT 1 FROM qq_bot_pet_actions WHERE app_id=$2 AND sandbox=$3 AND group_id=$4 AND member_id=$5 AND action=$6 AND created_at>NOW()-INTERVAL '60 seconds')`, j.ID, c.AppID, c.Sandbox, j.GroupID, j.MemberID, action).Scan(&scene.reply, &recent)
		if err != nil {
			return scene, err
		}
		switch {
		case scene.reply != "": // A repeated job uses its original response.
		case recent && (cmd.verb == "喂食" || cmd.verb == "陪玩" || cmd.verb == "训练"):
			scene.reply = "刚刚互动过啦，一分钟后再来，其他群友可以接着陪我。"
		default:
			var changed bool
			scene.reply, changed = petMutation(scene.profile, &scene.state, cmd, j.MemberID)
			if changed {
				raw, err := json.Marshal(scene.state)
				if err != nil {
					return scene, err
				}
				if _, err = tx.ExecContext(ctx, `UPDATE qq_bot_group_pets SET state=$4 WHERE app_id=$1 AND sandbox=$2 AND group_id=$3`, c.AppID, c.Sandbox, j.GroupID, string(raw)); err != nil {
					return scene, err
				}
				if _, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_pet_actions(app_id,sandbox,group_id,job_id,member_id,action,reply) VALUES($1,$2,$3,$4,$5,$6,$7)`, c.AppID, c.Sandbox, j.GroupID, j.ID, j.MemberID, action, scene.reply); err != nil {
					return scene, err
				}
				if cmd.verb == "喂食" || cmd.verb == "陪玩" {
					if _, err = tx.ExecContext(ctx, `INSERT INTO qq_bot_pet_friends(app_id,sandbox,group_id,member_id,bond) VALUES($1,$2,$3,$4,1) ON CONFLICT(app_id,sandbox,group_id,member_id) DO UPDATE SET bond=qq_bot_pet_friends.bond+1`, c.AppID, c.Sandbox, j.GroupID, j.MemberID); err != nil {
						return scene, err
					}
				}
			}
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT bond FROM qq_bot_pet_friends WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND member_id=$4),0)`, c.AppID, c.Sandbox, j.GroupID, j.MemberID).Scan(&scene.bond)
	if err != nil {
		return scene, err
	}
	return scene, tx.Commit()
}

func (s *Service) sendGroupPet(ctx context.Context, c Config, j Job, arg string) error {
	cmd := parsePetCommand(arg)
	scene, err := s.petTurn(ctx, c, j, cmd)
	if errors.Is(err, sql.ErrNoRows) {
		return s.send(ctx, c, j, "本群还没有群宠。管理员可以在后台「QQ 机器人 → 群管理 → 群宠领养」生成形象并确认领养。", nil, 1)
	}
	if err != nil {
		return err
	}
	keyboard := petHomeKeyboard()
	var photo []byte
	if cmd.verb == "聊天" {
		for _, trick := range scene.state.Tricks {
			if trick.Approved && trick.Cue == cmd.arg {
				cmd = petCommand{"表演", trick.Action}
				break
			}
		}
	}
	switch cmd.verb {
	case "查看", "换上", "脱下":
		photo, err = petPortrait(scene.base, scene.state.Outfit, scene.profile.Fit)
		if scene.reply == "" {
			scene.reply = "我在这儿！"
		}
		var worn []string
		for _, slot := range petSlots {
			if name := scene.state.Outfit[slot]; name != "" {
				worn = append(worn, name)
			}
		}
		look := "基础造型"
		if len(worn) > 0 {
			look = strings.Join(worn, "、")
		}
		scene.reply += "\n穿搭：" + look
		for _, name := range petSkills {
			if skill := scene.state.Skills[name]; skill.Count > 0 && !skill.learned() {
				scene.reply += fmt.Sprintf("\n在学%s：%d/5 次，%d/3 位老师", name, skill.Count, len(skill.Teachers))
			}
		}
	case "衣柜":
		if cmd.arg == "" || !slices.Contains(petSlots, cmd.arg) {
			scene.reply = "这是全群的衣柜。每行从左到右："
			var catalog []garment
			for _, slot := range petSlots {
				var labels []string
				items := availableGarments(scene.state, slot)
				for _, item := range items {
					label := item.Name
					if scene.state.Outfit[slot] == item.Name {
						label += "（穿着中）"
					}
					labels = append(labels, label)
				}
				catalog = append(catalog, items...)
				scene.reply += "\n" + slot + " · " + strings.Join(labels, "、")
			}
			keyboard = petKeyboard("衣柜 上衣", "衣柜 裤子", "衣柜 鞋子", "衣柜 配饰", "查看")
			photo, err = wardrobePhoto(catalog)
		} else {
			items := availableGarments(scene.state, cmd.arg)
			photo, err = wardrobePhoto(items)
			var buttons, labels []string
			for _, item := range items {
				label := item.Name
				if scene.state.Outfit[cmd.arg] == item.Name {
					label += "（穿着中）"
				}
				labels = append(labels, label)
				buttons = append(buttons, "换上 "+item.Name)
			}
			if scene.state.Outfit[cmd.arg] != "" {
				buttons = append(buttons, "脱下 "+cmd.arg)
			}
			keyboard = petKeyboard(append(buttons, "衣柜", "查看")...)
			scene.reply = cmd.arg + " · 从左到右：" + strings.Join(labels, "、")
			if cmd.arg == "配饰" && !scene.state.Skills["握手"].learned() {
				scene.reply += "\n共同教会握手可解锁纪念领结。"
			}
		}
	case "训练":
		var buttons []string
		for _, name := range petSkills {
			if scene.state.Skills[name].learned() {
				buttons = append(buttons, name)
			} else {
				buttons = append(buttons, "训练 "+name)
			}
		}
		keyboard = petKeyboard(append(buttons, "查看")...)
	case "口令", "教口令", "赞同":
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
	case "表演":
		if !scene.state.Skills[cmd.arg].learned() {
			scene.reply = "我还在学" + cmd.arg + "，一起来教我吧！"
			keyboard = petKeyboard("训练 "+cmd.arg, "查看")
		} else {
			scene.reply = map[string]string{"握手": "伸出小手，和你轻轻握了一下。", "转圈": "踮起脚尖，在你面前转了一整圈。", "捡球": "追着小球跑了一圈，把球送回你的手里。"}[cmd.arg]
		}
	case "回忆":
		scene.reply = strings.Join(scene.state.Memories, "\n")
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
	if err != nil {
		return err
	}
	text := "**" + scene.profile.Name + "**　" + scene.state.summary() + fmt.Sprintf("　·　与你的亲密度 %d\n", scene.bond) + scene.reply
	seq := 1
	if len(photo) > 0 {
		imageJob := j
		imageJob.TransientReply = true
		sendErr := s.send(ctx, c, imageJob, scene.profile.Name, photo, seq)
		var rejected *qqRequestError
		switch {
		case sendErr == nil:
			seq++
		case errors.Is(sendErr, errGroupImageUpload):
			text += "\n图片上传失败，可以点「查看」再试。"
		case errors.As(sendErr, &rejected):
			seq++
			text += "\nQQ 暂未接收图片，可以点「查看」再试。"
		default:
			return sendErr
		}
	}
	return s.sendFormattedWithKeyboard(ctx, c, j, text, nil, seq, keyboard)
}
