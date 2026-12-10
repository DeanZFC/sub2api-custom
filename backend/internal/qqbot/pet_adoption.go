package qqbot

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed pet_tuanzi.jpg
var tuanziPortrait []byte

type PetProfile struct {
	Name        string `json:"name"`
	Alias       string `json:"alias"`
	Appearance  string `json:"appearance"`
	Personality string `json:"personality"`
	Food        string `json:"food"`
	Fit         PetFit `json:"fit"`
}

type PetAdminView struct {
	Profile   PetProfile `json:"profile"`
	PreviewID string     `json:"preview_id"`
	Adopted   bool       `json:"adopted"`
	Image     []byte     `json:"image"`
	Cues      []string   `json:"cues,omitempty"`
}

var petNamePattern = regexp.MustCompile(`^[\p{L}\p{N}]{2,12}$`)

func (p PetProfile) validate(c Config) error {
	if p.Name == "" {
		return errors.New("请填写群宠名字")
	}
	for _, name := range []string{p.Name, p.Alias} {
		if name == "" {
			continue
		}
		if !petNamePattern.MatchString(name) {
			return errors.New("名字和昵称须为 2～12 个汉字、字母或数字")
		}
		if cmd, _ := command(name, c.CustomCommands...); cmd != "" {
			return errors.New("群宠称呼与机器人指令重复")
		}
	}
	if utf8.RuneCountInString(p.Appearance) > 400 || utf8.RuneCountInString(p.Personality) > 80 || utf8.RuneCountInString(p.Food) > 20 {
		return errors.New("外观最多 400 字、最多 80 字的性格和最多 20 字的喜爱食物")
	}
	return nil
}

func petScope(c Config, app string, sandbox bool, group string) error {
	if app == "" || c.AppID != app || c.Sandbox != sandbox || !c.allows(group) {
		return errors.New("请选择当前机器人已保存的允许群")
	}
	return nil
}

func (s *Service) AdminPet(ctx context.Context, app string, sandbox bool, group string) (*PetAdminView, error) {
	c, err := s.Config(ctx)
	if err != nil {
		return nil, err
	}
	if err = petScope(c, app, sandbox, group); err != nil {
		return nil, err
	}
	v := PetAdminView{}
	var profile, base, look, raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT preview_id,adopted,profile,portrait,outfit_portrait,state FROM qq_bot_group_pets WHERE app_id=$1 AND sandbox=$2 AND group_id=$3`, app, sandbox, group).Scan(&v.PreviewID, &v.Adopted, &profile, &base, &look, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(profile, &v.Profile); err != nil {
		return nil, err
	}
	var state petState
	if err = json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	v.Image = base
	if v.Adopted {
		for _, trick := range state.Tricks {
			v.Cues = append(v.Cues, trick.Cue)
		}
		v.Image, err = (petScene{profile: v.Profile, state: state, base: base, look: look}).portrait()
	}
	return &v, err
}

const claimPetLeaseSQL = `INSERT INTO qq_bot_pet_preview_leases(app_id,sandbox,group_id,token) VALUES($1,$2,$3,$4)
	ON CONFLICT(app_id,sandbox,group_id) DO UPDATE SET token=EXCLUDED.token,started_at=NOW()
	WHERE qq_bot_pet_preview_leases.started_at<NOW()-INTERVAL '5 minutes'`

// Reserve a short lease and both image counters in one transaction. No SQL
// transaction remains open while the upstream model generates the portrait.
func (s *Service) reservePetPreview(ctx context.Context, app string, sandbox bool, group, previous, token string, p PetProfile) (Config, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Config{}, err
	}
	defer tx.Rollback()
	c, err := s.lockConfig(ctx, tx)
	if err != nil {
		return c, err
	}
	if err = petScope(c, app, sandbox, group); err != nil {
		return c, err
	}
	if err = p.validate(c); err != nil {
		return c, err
	}
	custom := strings.TrimSpace(p.Appearance) != ""
	base, key := imageConnection(c)
	if custom && (!c.ImageEnabled || c.groupPolicy(group).DisableImages || base == "" || key == "" || c.ImageModel == "") {
		return c, errors.New("请先启用并保存本群可用的生图连接和模型")
	}
	result, err := tx.ExecContext(ctx, claimPetLeaseSQL, app, sandbox, group, token)
	if err != nil {
		return c, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return c, err
	}
	if n == 0 {
		return c, errors.New("本群已有形象正在生成，请稍后刷新")
	}
	var version string
	var adopted bool
	err = tx.QueryRowContext(ctx, `SELECT preview_id,adopted FROM qq_bot_group_pets WHERE app_id=$1 AND sandbox=$2 AND group_id=$3`, app, sandbox, group).Scan(&version, &adopted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return c, err
	}
	if adopted || version != previous {
		return c, errors.New("本群领养状态已变更，请刷新")
	}
	if !custom {
		return c, tx.Commit()
	}
	if err = reserveCounter(ctx, tx, app, "all", "image", c.TotalDailyImageLimit); err != nil {
		return c, err
	}
	if err = reserveCounter(ctx, tx, app, "group:"+group, "image", c.groupLimit(group, "image")); err != nil {
		return c, err
	}
	return c, tx.Commit()
}

func (s *Service) PreviewPet(ctx context.Context, app string, sandbox bool, group, previous string, p PetProfile) (*PetAdminView, error) {
	token := randomID()
	c, err := s.reservePetPreview(ctx, app, sandbox, group, previous, token, p)
	if err != nil {
		return nil, err
	}
	defer s.releasePetLease(ctx, app, sandbox, group, token)
	portrait := tuanziPortrait
	if strings.TrimSpace(p.Appearance) != "" {
		prompt := "按描述绘制单个角色，保留描述中的身体比例、服饰和画风。角色正面朝向镜头，采用自然姿态，全身完整居中。正方形浅色背景，无文字或边框。\n初始形象：" + p.Appearance
		c.ImageSize = "1024x1024"
		c.ImageOutputFormat = ""
		portrait, err = s.generateImage(ctx, c, prompt)
		if err != nil {
			return nil, err
		}
	}
	p.Fit = PetFit{Scale: 100}
	portrait, err = petPortrait(portrait, nil, p.Fit)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO qq_bot_group_pets(app_id,sandbox,group_id,preview_id,profile,portrait)
	SELECT $1,$2,$3,$4,$5,$6 WHERE EXISTS(SELECT 1 FROM qq_bot_pet_preview_leases WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND token=$4)
	ON CONFLICT(app_id,sandbox,group_id) DO UPDATE SET preview_id=EXCLUDED.preview_id,profile=EXCLUDED.profile,portrait=EXCLUDED.portrait
	WHERE NOT qq_bot_group_pets.adopted AND qq_bot_group_pets.preview_id=$7`, app, sandbox, group, token, string(raw), portrait, previous)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errors.New("预览已被另一位管理员更新，请刷新")
	}
	return s.AdminPet(ctx, app, sandbox, group)
}

func (s *Service) releasePetLease(ctx context.Context, app string, sandbox bool, group, token string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, _ = s.db.ExecContext(cleanup, `DELETE FROM qq_bot_pet_preview_leases WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND token=$4`, app, sandbox, group, token)
}

// Replace only the selected group's artwork. Keep the adoption and learned interactions.
func (s *Service) UseTuanziPortrait(ctx context.Context, app string, sandbox bool, group, version string) (*PetAdminView, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := s.lockConfig(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = petScope(c, app, sandbox, group); err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE qq_bot_group_pets SET portrait=$5,preview_id=$6,outfit_label='',outfit_portrait=NULL,look_version=look_version+1,
	    profile=jsonb_set(profile,'{appearance}','""'),state=jsonb_set(state,'{Outfit}','{}')
	    WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND adopted AND preview_id=$4`, app, sandbox, group, version, tuanziPortrait, randomID())
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, errors.New("群宠形象已变更，请刷新")
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return s.AdminPet(ctx, app, sandbox, group)
}

func (s *Service) AdoptPet(ctx context.Context, app string, sandbox bool, group, version string, profile PetProfile, fit PetFit) (*PetAdminView, error) {
	if !fit.valid() || version == "" {
		return nil, errors.New("请先选择并检查形象预览")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := s.lockConfig(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = petScope(c, app, sandbox, group); err != nil {
		return nil, err
	}
	if err = profile.validate(c); err != nil {
		return nil, err
	}
	profile.Fit = fit
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	state, err := json.Marshal(newPetState(time.Now()))
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE qq_bot_group_pets SET adopted=true,state=$5,profile=$6::jsonb
	WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND preview_id=$4 AND NOT adopted AND profile->>'appearance'=$7`, app, sandbox, group, version, string(state), string(profileJSON), profile.Appearance)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, errors.New("预览已变更或本群已领养，请刷新")
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return s.AdminPet(ctx, app, sandbox, group)
}

func (s *Service) ForgetPetCue(ctx context.Context, app string, sandbox bool, group, cue string) (*PetAdminView, error) {
	if !petNamePattern.MatchString(cue) {
		return nil, errors.New("请选择已有群宠口令")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := s.lockConfig(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = petScope(c, app, sandbox, group); err != nil {
		return nil, err
	}
	// Update just the trick list. PostgreSQL takes the same pet row lock used
	// for care actions and rechecks the current state on concurrent updates.
	_, err = tx.ExecContext(ctx, `UPDATE qq_bot_group_pets SET state=jsonb_set(state,'{Tricks}',
		COALESCE((SELECT jsonb_agg(t ORDER BY ordinal) FROM jsonb_array_elements(state->'Tricks') WITH ORDINALITY AS tricks(t,ordinal) WHERE t->>'Cue'<>$4),'[]'::jsonb))
		WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND adopted AND jsonb_typeof(state->'Tricks')='array'`, app, sandbox, group, cue)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return s.AdminPet(ctx, app, sandbox, group)
}
