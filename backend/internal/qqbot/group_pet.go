package qqbot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var petSlots = []string{"上衣", "裤子", "鞋子", "配饰"}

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
	if e.Author.Bot || !c.Enabled || c.groupPolicy(e.GroupID).DisablePet || !c.allows(e.GroupID) || e.Author.MemberID == "" || s.db == nil {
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
	if cmd, arg := command(text, c.CustomCommands...); cmd != "" {
		return arg, cmd == "群宠", nil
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
	if !ok {
		for _, target := range []string{name, alias} {
			if target == "" {
				continue
			}
			for _, prefix := range []string{"给", "帮", "让"} {
				if rest, found := strings.CutPrefix(text, prefix+target); found && parsePetCommand(rest).verb == "换装" {
					return rest, true, nil
				}
			}
		}
		// An ordinary photo caption may describe clothes without asking the pet to wear them.
		cmd := parsePetText(text, len(ownImageAttachments(e)) == 0)
		if cmd.verb == "换装" || strings.HasPrefix(text, "训练") || strings.HasPrefix(text, "来练") || cmd.verb == "表演" {
			return text, true, nil
		}
	}
	return arg, ok, nil
}

// Allow a short clothing description on its own. Ordinary questions and group chat
// about someone's clothes must continue through the normal message path.
var petGarment = regexp.MustCompile(`(?i)(?:卫衣|外套|夹克|风衣|衬衫|连帽衫|开衫|毛衣|背心|马甲|T恤|裙|裤|靴|鞋|帽|围巾|礼服|汉服|西装|套装|手套|耳环|项链|领带|眼镜|背包)(?:子)?$`)

func petOutfitDescription(text string) bool {
	if text == "" || utf8.RuneCountInString(text) > 90 || strings.ContainsAny(text, "？?。！!") || !petGarment.MatchString(text) {
		return false
	}
	for _, word := range []string{"我", "你", "他", "她", "谁", "买", "今天", "昨天", "不是", "喜欢", "不想", "不穿", "这件", "那件", "多少钱"} {
		if strings.Contains(text, word) {
			return false
		}
	}
	return true
}

type petCommand struct{ verb, arg string }

func parsePetCommand(text string) petCommand {
	return parsePetText(text, true)
}

func parsePetText(text string, allowOutfitDescription bool) petCommand {
	text = strings.Join(strings.Fields(text), " ")
	clothing := allowOutfitDescription && petOutfitDescription(text)
	text = strings.Trim(text, "。！？!?")
	if text == "恢复原造型" {
		return petCommand{verb: "恢复原造型"}
	}
	if text == "换装" || text == "换衣服" || strings.HasPrefix(text, "衣柜") {
		return petCommand{verb: "换装"}
	}
	for _, prefix := range []string{"换装", "换衣服", "换衣", "让他穿上", "让她穿上", "让它穿上", "只穿", "试穿", "穿搭", "搭配", "换上", "穿上", "戴上", "换一件", "换件", "换一套", "换一身", "穿一件", "脱下", "摘下"} {
		if rest, ok := strings.CutPrefix(text, prefix); ok {
			rest = strings.TrimSpace(rest)
			if rest != "" && (prefix == "脱下" || prefix == "摘下") {
				rest = prefix + rest
			}
			return petCommand{"换装", rest}
		}
	}
	for _, pair := range []struct{ prefix, verb string }{
		{"给你一条", "喂食"}, {"给你一颗", "喂食"}, {"给你一块", "喂食"}, {"给你", "喂食"}, {"喂食", "喂食"},
		{"教口令", "教口令"}, {"赞同", "赞同"}, {"来练", "训练"}, {"训练", "训练"}, {"教你", "训练"}, {"教", "训练"}, {"表演", "表演"},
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

	if clothing {
		return petCommand{"换装", text}
	}
	return petCommand{"聊天", text}
}
func petKeyboard(commands ...string) *messageKeyboard {
	var buttons []keyboardButton
	for _, arg := range commands {
		label := arg
		for _, prefix := range []string{"表演 ", "训练 "} {
			label = strings.TrimPrefix(label, prefix)
		}
		cmd := strings.TrimSpace("群宠 " + arg)
		buttons = append(buttons, helpCommandButton(label, "pet:"+arg, cmd))
	}
	return helpKeyboard(buttons)
}

func petHomeKeyboard() *messageKeyboard {
	return petKeyboard("查看", "喂食", "摸摸头", "训练", "换装", "回忆", "口令", "食物")
}
func petMutation(p PetProfile, s *petState, cmd petCommand, member string) (string, bool) {
	switch cmd.verb {
	case "教口令":
		fields := strings.SplitN(cmd.arg, " ", 2)
		if len(fields) != 2 || !petNamePattern.MatchString(fields[0]) || parsePetCommand(fields[0]).verb != "聊天" || s.Skills[fields[0]].Count > 0 {
			return "给学会的动作起个口令，例如「群宠 教口令 开工啦 双手比心」。", false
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
		return "记住啦！再请一位群友赞同「" + fields[0] + "」，就可以喊它来表演" + replyPlainLabel(fields[1]) + "。", true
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
			return "学会啦！以后喊「" + p.Name + "，" + trick.Cue + "」，我就表演" + replyPlainLabel(trick.Action) + "。", true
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
		if cmd.arg == "" {
			return "想学什么动作？发「群宠 训练 双手在头顶比心」，其他群友可以接着教。", false
		}
		if utf8.RuneCountInString(cmd.arg) > 100 {
			return "动作描述请控制在 100 字以内。", false
		}
		skill := s.Skills[cmd.arg]
		if skill.learned() {
			return "这个动作我已经学会啦，喊「" + p.Name + "，" + replyPlainLabel(cmd.arg) + "」就能表演。", false
		}
		skill.Count = min(5, skill.Count+1)
		if len(skill.Teachers) < 3 && !slices.Contains(skill.Teachers, member) {
			skill.Teachers = append(skill.Teachers, member)
		}
		s.Skills[cmd.arg] = skill
		if skill.learned() {
			memory := "在群友们的帮助下学会了" + replyPlainLabel(cmd.arg) + "。"
			s.Memories = append(s.Memories, memory)
			return memory, true
		}
		return fmt.Sprintf("一起练习%s：已练 %d/5 次，已有 %d/3 位老师。", replyPlainLabel(cmd.arg), skill.Count, len(skill.Teachers)), true

	}
	return "", false
}

type petScene struct {
	profile   PetProfile
	state     petState
	base      []byte
	look      []byte
	lookLabel string
	version   int64
	changed   bool
	reply     string
	bond      int
}

func (s *Service) petTurn(ctx context.Context, c Config, j Job, cmd petCommand, persist bool) (petScene, error) {
	var scene petScene
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return scene, err
	}
	defer tx.Rollback()
	if persist {
		current, err := s.lockConfig(ctx, tx)
		if err != nil {
			return scene, err
		}
		if !current.petAvailable(c, j.GroupID) {
			return scene, ErrDisabled
		}
	}
	var profile, state []byte
	query := `SELECT profile,state,portrait,outfit_portrait,outfit_label,look_version FROM qq_bot_group_pets WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND adopted`
	mutates := false
	switch cmd.verb {
	case "喂食", "陪玩", "训练", "教口令", "赞同":
		mutates = true
		query += " FOR UPDATE"
	}
	err = tx.QueryRowContext(ctx, query, c.AppID, c.Sandbox, j.GroupID).Scan(&profile, &state, &scene.base, &scene.look, &scene.lookLabel, &scene.version)
	if err != nil {
		return scene, err
	}
	if err = json.Unmarshal(profile, &scene.profile); err != nil {
		return scene, err
	}
	if err = json.Unmarshal(state, &scene.state); err != nil {
		return scene, err
	}
	if scene.state.Skills == nil {
		scene.state.Skills = map[string]petSkill{}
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
			scene.reply, scene.changed = petMutation(scene.profile, &scene.state, cmd, j.MemberID)
			if scene.changed && persist {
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
