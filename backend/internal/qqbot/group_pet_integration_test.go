//go:build integration

package qqbot

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupPetAdoptionAndGroupConversation(t *testing.T) {
	db := testDB(t)
	s := savedBot(t, db)
	ctx := context.Background()
	c, err := s.Config(ctx)
	require.NoError(t, err)
	var replies []qqTestReply
	var photos []string
	var mu sync.Mutex
	uploads := 0
	materials := make(map[string]markdownImage)
	pictures := make(map[string]string)
	const appearance = "一只四足着地、尾巴蓬松的橘猫，水彩风格"
	var prepare struct {
		Name string `json:"file_name"`
		MIME string `json:"content_type"`
		Size int    `json:"file_size"`
		MD5  string `json:"md5"`
		SHA1 string `json:"sha1"`
	}
	put := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		require.Equal(t, http.MethodPut, r.Method)
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("X-Union-Appid"))
		require.Equal(t, prepare.MIME, r.Header.Get("Content-Type"))
		data, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Equal(t, "image/jpeg", http.DetectContentType(data))
		require.Len(t, data, prepare.Size)
		require.Equal(t, fmt.Sprintf("%x", md5.Sum(data)), prepare.MD5)
		require.Equal(t, fmt.Sprintf("%x", sha1.Sum(data)), prepare.SHA1)
		uploads++
		pictures[prepare.Name] = base64.StdEncoding.EncodeToString(data)
		w.Header().Set("ETag", `"`+prepare.MD5+`"`)
	}))
	defer put.Close()
	const mediaURL = "qqbot-media://image/v1/"
	mode := ""
	var attempts int
	generations := 0
	var editPrompts []string
	var editSources []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v1/images/generations":
			generations++
			var request struct {
				Prompt string `json:"prompt"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			require.Equal(t, appearance, request.Prompt)
			fmt.Fprintf(w, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(testInputPNG(t)))
		case "/v1/images/edits":
			require.NoError(t, r.ParseMultipartForm(24<<20))
			files := r.MultipartForm.File["image"]
			if len(files) == 0 {
				files = r.MultipartForm.File["image[]"]
			}
			require.NotEmpty(t, files)
			if len(files) == 2 {
				ref, err := files[1].Open()
				require.NoError(t, err)
				garment, err := io.ReadAll(ref)
				require.NoError(t, err)
				require.NoError(t, ref.Close())
				require.Equal(t, testInputPNG(t), garment)
				require.Contains(t, r.FormValue("prompt"), "第二张图")
			}
			editPrompts = append(editPrompts, r.FormValue("prompt"))
			editSources = append(editSources, len(files))
			require.Nil(t, replies[len(replies)-1].Keyboard, "the notice must precede editing")
			if mode == "failed edit" {
				http.Error(w, "failed", http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(tuanziPortrait))
		case "/v1/chat/completions":
			var body struct {
				Messages []Message `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Contains(t, body.Messages[0].Content, "团子")
			require.Contains(t, body.Messages[0].Content, "活泼")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"我们一起玩吧！"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
		case "/token":
			fmt.Fprint(w, `{"access_token":"test-only","expires_in":7200}`)
		case "/v2/media-images":
			require.Equal(t, http.MethodGet, r.Method)
			if mode == "quota full" || mode == "upload rejected" {
				fmt.Fprint(w, `{"images":[]}`)
				return
			}
			if r.URL.Query().Get("cursor") == "" {
				fmt.Fprint(w, `{"images":[],"next_cursor":"older+page"}`)
				return
			}
			require.Equal(t, "older+page", r.URL.Query().Get("cursor"))
			listed := make([]markdownImage, 0, len(materials))
			for _, material := range materials {
				listed = append(listed, material)
			}
			require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"images": listed}))
		case "/v2/media-images/prepare":
			if mode == "upload rejected" {
				http.Error(w, `{"code":40035006}`, http.StatusBadGateway)
				return
			}
			if mode == "quota full" {
				http.Error(w, `{"code":40035007}`, http.StatusBadRequest)
				return
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&prepare))
			require.True(t, strings.HasSuffix(prepare.Name, ".jpg"))
			require.Equal(t, "image/jpeg", prepare.MIME)
			fmt.Fprintf(w, `{"upload_id":"upload","presigned_url":%q}`, put.URL)
		case "/v2/media-images/complete":
			var request map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			require.Equal(t, map[string]string{"upload_id": "upload", "md5": prepare.MD5}, request)
			material := markdownImage{ID: prepare.Name, URL: mediaURL + prepare.Name, FileName: prepare.Name}
			materials[prepare.Name] = material
			require.NoError(t, json.NewEncoder(w).Encode(material))
		case "/v2/groups/group/messages", "/v2/groups/other-group/messages":
			reply := readQQTestReply(t, r)
			attempts++
			if strings.Contains(reply.text(), mediaURL) {
				switch mode {
				case "message rejected":
					http.Error(w, `{"code":40035009}`, http.StatusBadRequest)
					return
				case "connection lost":
					panic(http.ErrAbortHandler)
				}
				start := strings.Index(reply.text(), mediaURL) + len(mediaURL)
				end := strings.IndexByte(reply.text()[start:], ')')
				require.NotEqual(t, -1, end)
				name := reply.text()[start : start+end]
				require.Contains(t, materials, name)
				photos = append(photos, pictures[name])
			}
			replies = append(replies, reply)
			fmt.Fprintf(w, `{"id":"sent-%d"}`, len(replies))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s.tokenURL, s.qqURL = server.URL+"/token", server.URL
	s.http.Transport = put.Client().Transport
	c.ImageEnabled = true
	c.BaseURL = server.URL + "/v1"
	c.ImageModel = "test"
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	profile := PetProfile{Name: "团子", Alias: "团团", Appearance: appearance, Food: "草莓"}
	_, err = s.PreviewPet(ctx, c.AppID, !c.Sandbox, "group", PetPreviewRequest{Profile: profile})
	require.Error(t, err)
	preview, err := s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", PetPreviewRequest{Profile: profile})
	require.NoError(t, err)
	require.NotEmpty(t, preview.Image)
	require.False(t, preview.Adopted)
	_, err = s.AdoptPet(ctx, c.AppID, c.Sandbox, "group", "stale", profile, PetFit{Scale: 100})
	require.Error(t, err)
	// Previously saved previews can still be adopted after removing the body selector.
	_, err = db.ExecContext(ctx, `UPDATE qq_bot_group_pets SET profile=profile || '{"body":"character"}'::jsonb WHERE app_id=$1 AND sandbox=$2 AND group_id=$3 AND preview_id=$4`, c.AppID, c.Sandbox, "group", preview.PreviewID)
	require.NoError(t, err)
	profile.Personality = "活泼" // Updating the name or personality does not regenerate the image.
	active, err := s.AdoptPet(ctx, c.AppID, c.Sandbox, "group", preview.PreviewID, profile, PetFit{Scale: 101})
	require.NoError(t, err)
	require.True(t, active.Adopted)
	_, err = s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", PetPreviewRequest{PreviewID: preview.PreviewID, Profile: profile})
	require.Error(t, err)
	require.Equal(t, 1, generations)
	c.DailyImageLimit = 50
	c.TotalDailyImageLimit = 100
	c.HistoryMessages = 0
	c.Autonomous.Enabled = false
	c.ChatDisabled = true
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	send := func(group, member, id, content, event string, attachments ...Attachment) {
		t.Helper()
		e := Event{ID: id, GroupID: group, Content: content, Attachments: attachments}
		e.Author.MemberID = member
		raw, _ := json.Marshal(e)
		require.NoError(t, s.Enqueue(ctx, c, Payload{Type: event, ID: id, Data: raw}))
		s.runOne(ctx)
		if mode == "" || mode == "failed edit" {
			var status, detail string
			err := db.QueryRowContext(ctx, `SELECT status,error FROM qq_bot_jobs WHERE message_id=$1`, id).Scan(&status, &detail)
			if err == nil {
				require.NotEqual(t, "delivery_failed", status, detail)
			}
		}
	}
	send("group", "a", "look", "团团", groupMessageCreate)
	require.Len(t, replies, 2)
	require.Equal(t, 2, attempts)
	require.Nil(t, replies[0].Keyboard)
	require.NotContains(t, replies[0].text(), mediaURL)
	require.Equal(t, 2, replies[1].MsgType)
	require.Equal(t, 2, replies[1].Sequence)
	require.Contains(t, replies[1].text(), "![群宠 #600px #600px]("+mediaURL)
	require.Contains(t, replies[1].text(), "穿搭：基础造型")
	require.Equal(t, "群宠 喂食", replies[1].Keyboard.Content.Rows[0].Buttons[1].Action.Data)
	send("group", "a", "feed", "团子，给你一颗草莓", groupMessageCreate)
	send("group", "a", "feed", "团子，给你一颗草莓", groupAtMessageCreate)
	require.Len(t, replies, 4)
	require.Contains(t, replies[3].text(), "70/100")
	require.Contains(t, replies[3].text(), "亲密度 1")
	require.Len(t, editPrompts, 1)
	require.Contains(t, editPrompts[0], "草莓")
	beforeView := uploads
	send("group", "a", "look-again", "团团", groupMessageCreate)
	require.Equal(t, beforeView, uploads)
	require.Equal(t, photos[0], photos[len(photos)-1])
	send("group", "a", "feed-again", "群宠 喂食", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "一分钟")
	picture := Attachment{ContentType: "image/png", URL: "https://qq.test/garment"}
	downloads := 0
	s.imageDownload = func(_ context.Context, url string) ([]byte, error) {
		downloads++
		require.Equal(t, picture.URL, url)
		return testInputPNG(t), nil
	}
	beforePictures, editsBeforePictures := len(replies), len(editPrompts)
	send("group", "b", "image-only", "", groupMessageCreate, picture)
	send("group", "b", "image-question", "图里是什么？", groupMessageCreate, picture)
	send("group", "b", "image-caption", "刚刚试穿了一下", groupMessageCreate, picture)
	send("group", "b", "image-garment", "图里的蓝色外套", groupMessageCreate, picture)
	require.Len(t, replies, beforePictures)
	send("group", "b", "image-at", "<@!bot>", groupAtMessageCreate, picture)
	send("group", "b", "image-view", "群宠", groupMessageCreate, picture)
	require.Contains(t, replies[len(replies)-1].text(), "穿搭：基础造型")
	require.Len(t, editPrompts, editsBeforePictures)
	send("group", "b", "feed-other", "群宠 喂食", groupMessageCreate, picture)
	require.Contains(t, replies[len(replies)-1].text(), "85/100")
	require.Equal(t, 1, editSources[len(editSources)-1])
	require.Zero(t, downloads)
	send("group", "b", "wardrobe", "群宠 衣柜 上衣", groupAtMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "「群宠 换装」和一张衣物图")
	send("group", "b", "wear", "群宠 换上 红色卫衣 蓝跑鞋", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "红色卫衣 蓝跑鞋")
	require.NotEqual(t, photos[0], photos[len(photos)-1])
	adopted, err := s.AdminPet(ctx, c.AppID, c.Sandbox, "group")
	require.NoError(t, err)
	require.Equal(t, base64.StdEncoding.EncodeToString(adopted.Image), photos[len(photos)-1])
	send("group", "b", "image-outfit", "群宠 换装", groupMessageCreate, picture)
	require.Equal(t, 1, downloads)
	require.Contains(t, replies[len(replies)-2].text(), "换衣中")
	require.Contains(t, replies[len(replies)-1].text(), "群友提供的衣物")
	require.Equal(t, 2, editSources[len(editSources)-1])
	mode = "failed edit"
	send("group", "c", "failed-move", "团子，训练 倒立", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "没有生成新图")
	mode = ""
	before := len(replies)
	send("other-group", "b", "elsewhere", "团子", groupMessageCreate)
	send("group", "b", "unrelated", "我买了个团子", groupMessageCreate)
	require.Len(t, replies, before)
	send("other-group", "b", "other-pet", "群宠", groupAtMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "还没有群宠")
	for i := range 5 {
		send("group", fmt.Sprintf("teacher-%d", i), fmt.Sprintf("training-%d", i), "群宠 训练 在头顶 比心", groupAtMessageCreate)
	}
	require.Contains(t, replies[len(replies)-1].text(), "学会了在头顶 比心")
	send("group", "a", "teach", "群宠 教口令 开工啦 在头顶 比心", groupAtMessageCreate)
	send("group", "b", "approve", "群宠 赞同 开工啦", groupMessageCreate)
	send("group", "c", "perform", "团子，开工啦", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "看我的「在头顶 比心」")
	active, err = s.ForgetPetCue(ctx, c.AppID, c.Sandbox, "group", "开工啦")
	require.NoError(t, err)
	require.Empty(t, active.Cues)
	c.ChatDisabled = false
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	send("group", "a", "chat", "团子，今天想做什么", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "群宠：团子")
	require.Contains(t, replies[len(replies)-1].text(), "我们一起玩吧")
	require.NotNil(t, replies[len(replies)-1].Keyboard)
	// Only a confirmed failure gets a text-and-buttons fallback.
	for _, tc := range []struct {
		mode                    string
		attempts, accepted, seq int
	}{
		{"upload rejected", 2, 2, 2},
		{"quota full", 2, 2, 2},
		{"message rejected", 3, 2, 3},
		{"connection lost", 2, 1, 0},
	} {
		mode = tc.mode
		start, sent := attempts, len(replies)
		send("group", "a", "fail-"+mode, "团子", groupMessageCreate)
		require.Equal(t, start+tc.attempts, attempts)
		require.Len(t, replies, sent+tc.accepted)
		if tc.seq != 0 {
			fallback := replies[len(replies)-1]
			if mode == "quota full" {
				require.Contains(t, fallback.text(), "QQ 素材库已满")
			} else {
				require.Contains(t, fallback.text(), "可以点「查看」再试")
			}
			require.NotContains(t, fallback.text(), mediaURL)
			require.Contains(t, fallback.text(), "饱食")
			require.Equal(t, tc.seq, fallback.Sequence)
			require.NotNil(t, fallback.Keyboard)
		}
	}
	mode = ""
	// A concurrent drawing owns the group lease; menus still work without another paid edit.
	_, err = db.ExecContext(ctx, claimPetLeaseSQL, c.AppID, c.Sandbox, "group", "in-flight")
	require.NoError(t, err)
	edits := len(editPrompts)
	send("group", "a", "busy", "群宠 换装 蓝色披风", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "上一张图还在生成")
	send("group", "a", "busy-look", "群宠", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "群友提供的衣物")
	require.Len(t, editPrompts, edits)
	s.releasePetLease(ctx, c.AppID, c.Sandbox, "group", "in-flight")
	send("group", "a", "restore", "群宠 恢复原造型", groupMessageCreate)
	require.Equal(t, photos[0], photos[len(photos)-1])
	c.ImageEnabled = false
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	preset, err := s.PreviewPet(ctx, c.AppID, c.Sandbox, "other-group", PetPreviewRequest{Profile: PetProfile{Name: "晓晓"}})
	require.NoError(t, err)
	require.NotEmpty(t, preset.Image)
	require.Equal(t, 1, generations)
	send("group", "d", "pet-head", "群宠 摸摸头", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "亲密度 1")
	require.Contains(t, replies[len(replies)-1].text(), "无法生成新图")
	// Disabled pets are absent from help and ignore old keyboard commands.
	c.GroupPolicies = []GroupPolicy{{GroupID: "group", DisablePet: true}}
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	before = len(replies)
	send("group", "a", "disabled", "群宠 喂食", groupAtMessageCreate)
	send("group", "a", "disabled-name", "团子", groupMessageCreate)
	require.Len(t, replies, before)
	help, err := s.loadHelpConfig(ctx, c, "group")
	require.NoError(t, err)
	page, _ := helpResponse(help, "group", "")
	require.NotContains(t, page, "群宠")
	scene, err := s.petTurn(ctx, c, Job{GroupID: "group"}, petCommand{verb: "查看"}, false)
	require.NoError(t, err)
	require.True(t, scene.state.Skills["在头顶 比心"].learned())
	require.NotContains(t, scene.state.Skills, "倒立")
	newLook, err := s.UseTuanziPortrait(ctx, c.AppID, c.Sandbox, "group", active.PreviewID)
	require.NoError(t, err)
	require.Equal(t, tuanziPortrait, newLook.Image)
	require.Equal(t, "团子", newLook.Profile.Name)
}

func TestGroupPetReplaceBasePortrait(t *testing.T) {
	db := testDB(t)
	s := savedBot(t, db)
	ctx := context.Background()
	c, err := s.Config(ctx)
	require.NoError(t, err)

	reference := testInputPNG(t)
	const editPrompt = "  保留真实肤质。\n只调整背景。  "
	const generationPrompt = "银发\n自然光"
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/v1/images/edits":
			file, _, err := r.FormFile("image")
			require.NoError(t, err)
			defer file.Close()
			uploaded, err := io.ReadAll(file)
			require.NoError(t, err)
			require.Equal(t, reference, uploaded)
			require.Equal(t, editPrompt, r.FormValue("prompt"))
		case "/v1/images/generations":
			var body struct{ Prompt string }
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, generationPrompt, body.Prompt)
		default:
			t.Errorf("unexpected model path %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(reference))
	}))
	defer server.Close()
	c.BaseURL, c.ImageModel, c.ImageEnabled = server.URL+"/v1", "test", true
	c.TotalDailyImageLimit, c.DailyImageLimit = 10, 10
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	profile := PetProfile{Name: "小马哥", Food: "苹果", Personality: "好奇"}
	_, err = s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", PetPreviewRequest{Profile: profile, ReferenceImage: reference})
	require.EqualError(t, err, "请输入生图提示词")
	initial, err := s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", PetPreviewRequest{Profile: profile})
	require.NoError(t, err)
	active, err := s.AdoptPet(ctx, c.AppID, c.Sandbox, "group", initial.PreviewID, profile, PetFit{Scale: 100})
	require.NoError(t, err)

	req := PetPreviewRequest{PreviewID: active.PreviewID, ReplacePortrait: true}
	_, err = s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", req)
	require.Error(t, err)
	req.ReferenceImage = []byte("not an image")
	_, err = s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", req)
	require.Error(t, err)
	req.ReferenceImage = reference
	req.Profile.Appearance = " \n "
	_, err = s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", req)
	require.EqualError(t, err, "请输入生图提示词")
	req.Profile.Appearance = editPrompt
	first, err := s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", req)
	require.NoError(t, err)
	require.NotNil(t, first.PortraitPreview)
	require.Equal(t, active.Image, first.Image)
	require.NotEqual(t, active.Image, first.PortraitPreview.Image)

	req.ReferenceImage = nil
	req.Profile.Appearance = generationPrompt
	second, err := s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", req)
	require.NoError(t, err)
	require.NotNil(t, second.PortraitPreview)
	read, err := s.AdminPet(ctx, c.AppID, c.Sandbox, "group")
	require.NoError(t, err)
	require.Equal(t, second, read)
	require.Equal(t, active.PreviewID, read.PreviewID)
	require.Equal(t, active.Image, read.Image)
	_, err = s.ConfirmPetPortrait(ctx, c.AppID, c.Sandbox, "group", active.PreviewID, first.PortraitPreview.ID)
	require.Error(t, err)
	_, err = s.ConfirmPetPortrait(ctx, c.AppID, c.Sandbox, "other-group", active.PreviewID, second.PortraitPreview.ID)
	require.Error(t, err)

	// A member trained and dressed the pet while the admin reviewed the portrait.
	_, err = db.Exec(`UPDATE qq_bot_group_pets SET state=state || '{"Full":70,"Skills":{"握手":{"Count":5}},"Outfit":{"上衣":"红色卫衣"}}'::jsonb,
		outfit_label='红色卫衣', outfit_portrait=portrait, look_version=12 WHERE group_id='group'`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO qq_bot_pet_friends(app_id,sandbox,group_id,member_id,bond) VALUES($1,$2,'group','friend',9)`, c.AppID, c.Sandbox)
	require.NoError(t, err)
	applied, err := s.ConfirmPetPortrait(ctx, c.AppID, c.Sandbox, "group", active.PreviewID, second.PortraitPreview.ID)
	require.NoError(t, err)
	require.True(t, applied.Adopted)
	require.Equal(t, second.PortraitPreview.Image, applied.Image)
	require.NotEqual(t, active.PreviewID, applied.PreviewID)
	expectedProfile := active.Profile
	expectedProfile.Appearance = generationPrompt
	require.Equal(t, expectedProfile, applied.Profile)
	scene, err := s.petTurn(ctx, c, Job{GroupID: "group"}, petCommand{verb: "查看"}, false)
	require.NoError(t, err)
	require.Empty(t, scene.look)
	require.Empty(t, scene.state.Outfit)
	require.Equal(t, 5, scene.state.Skills["握手"].Count)
	require.Equal(t, 70, scene.state.Full)
	require.EqualValues(t, 13, scene.version)
	var bond, used int
	require.NoError(t, db.QueryRow(`SELECT bond FROM qq_bot_pet_friends WHERE member_id='friend'`).Scan(&bond))
	require.Equal(t, 9, bond)
	require.NoError(t, db.QueryRow(`SELECT count FROM qq_bot_daily_usage WHERE scope='group:group' AND kind='image'`).Scan(&used))
	require.Equal(t, 2, used)
	_, err = s.ConfirmPetPortrait(ctx, c.AppID, c.Sandbox, "group", active.PreviewID, second.PortraitPreview.ID)
	require.Error(t, err)
	require.Equal(t, []string{"/v1/images/edits", "/v1/images/generations"}, calls)
}
