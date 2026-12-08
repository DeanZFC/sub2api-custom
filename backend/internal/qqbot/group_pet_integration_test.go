//go:build integration

package qqbot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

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
	generations := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v1/images/generations":
			generations++
			fmt.Fprintf(w, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(testInputPNG(t)))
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
		case "/v2/groups/group/files":
			var request struct {
				Data string `json:"file_data"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			photos = append(photos, request.Data)
			fmt.Fprint(w, `{"file_info":"test-image"}`)
		case "/v2/groups/group/messages", "/v2/groups/other-group/messages":
			replies = append(replies, readQQTestReply(t, r))
			fmt.Fprintf(w, `{"id":"sent-%d"}`, len(replies))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s.tokenURL, s.qqURL = server.URL+"/token", server.URL
	c.ImageEnabled = true
	c.BaseURL = server.URL + "/v1"
	c.ImageModel = "test"
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	profile := PetProfile{Name: "团子", Alias: "团团", Body: "character", Appearance: "黑发卡通人物", Food: "草莓"}
	_, err = s.PreviewPet(ctx, c.AppID, !c.Sandbox, "group", "", profile)
	require.Error(t, err)
	preview, err := s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", "", profile)
	require.NoError(t, err)
	require.NotEmpty(t, preview.Overlay)
	require.False(t, preview.Adopted)
	_, err = s.AdoptPet(ctx, c.AppID, c.Sandbox, "group", "stale", profile, PetFit{Scale: 100})
	require.Error(t, err)
	profile.Personality = "活泼" // Updating the name or personality does not regenerate the image.
	active, err := s.AdoptPet(ctx, c.AppID, c.Sandbox, "group", preview.PreviewID, profile, PetFit{Scale: 101})
	require.NoError(t, err)
	require.True(t, active.Adopted)
	_, err = s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", preview.PreviewID, profile)
	require.Error(t, err)
	require.Equal(t, 1, generations)
	c.ImageEnabled = false
	c.HistoryMessages = 0
	c.Autonomous.Enabled = false
	c.ChatDisabled = true
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	send := func(group, member, id, content, event string) {
		t.Helper()
		e := Event{ID: id, GroupID: group, Content: content}
		e.Author.MemberID = member
		raw, _ := json.Marshal(e)
		require.NoError(t, s.Enqueue(ctx, c, Payload{Type: event, ID: id, Data: raw}))
		s.runOne(ctx)
	}
	send("group", "a", "look", "团团", groupMessageCreate)
	require.Len(t, replies, 2)
	require.Equal(t, 7, replies[0].MsgType)
	require.Equal(t, 2, replies[1].MsgType)
	require.Equal(t, 2, replies[1].Sequence)
	require.Equal(t, "群宠 喂食", replies[1].Keyboard.Content.Rows[0].Buttons[1].Action.Data)
	send("group", "a", "feed", "团子，给你一颗草莓", groupMessageCreate)
	send("group", "a", "feed", "团子，给你一颗草莓", groupAtMessageCreate)
	require.Len(t, replies, 3)
	require.Contains(t, replies[2].text(), "70/100")
	require.Contains(t, replies[2].text(), "亲密度 1")
	send("group", "a", "feed-again", "群宠 喂食", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "一分钟")
	send("group", "b", "feed-other", "群宠 喂食", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "85/100")
	send("group", "b", "wardrobe", "群宠 衣柜 上衣", groupAtMessageCreate)
	require.Equal(t, "群宠 换上 红色卫衣", replies[len(replies)-1].Keyboard.Content.Rows[0].Buttons[0].Action.Data)
	send("group", "b", "wear", "群宠 换上 红色卫衣 蓝跑鞋", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "红色卫衣、蓝跑鞋")
	require.NotEqual(t, photos[0], photos[len(photos)-1])
	adopted, err := s.AdminPet(ctx, c.AppID, c.Sandbox, "group")
	require.NoError(t, err)
	require.Equal(t, base64.StdEncoding.EncodeToString(adopted.Image), photos[len(photos)-1])
	before := len(replies)
	send("other-group", "b", "elsewhere", "团子", groupMessageCreate)
	send("group", "b", "unrelated", "我买了个团子", groupMessageCreate)
	require.Len(t, replies, before)
	send("other-group", "b", "other-pet", "群宠", groupAtMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "还没有群宠")
	for i := range 5 {
		send("group", fmt.Sprintf("teacher-%d", i), fmt.Sprintf("training-%d", i), "群宠 训练 握手", groupAtMessageCreate)
	}
	require.Contains(t, replies[len(replies)-1].text(), "纪念领结")
	send("group", "a", "teach", "群宠 教口令 开工啦 握手", groupAtMessageCreate)
	send("group", "b", "approve", "群宠 赞同 开工啦", groupMessageCreate)
	send("group", "c", "perform", "团子，开工啦", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "握了一下")
	active, err = s.ForgetPetCue(ctx, c.AppID, c.Sandbox, "group", "开工啦")
	require.NoError(t, err)
	require.Empty(t, active.Cues)
	c.ChatDisabled = false
	_, err = s.SaveConfig(ctx, c)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	send("group", "a", "chat", "团子，今天想做什么", groupMessageCreate)
	require.Contains(t, replies[len(replies)-1].text(), "我们一起玩吧")
	require.NotNil(t, replies[len(replies)-1].Keyboard)
	// Two group members update separate slots at the same time.
	var wg sync.WaitGroup
	for i, command := range []string{"群宠 换上 棒球外套", "群宠 换上 工装裤"} {
		e := Event{ID: fmt.Sprintf("parallel-%d", i), GroupID: "group", Content: command}
		e.Author.MemberID = e.ID
		raw, _ := json.Marshal(e)
		require.NoError(t, s.Enqueue(ctx, c, Payload{Type: groupAtMessageCreate, ID: e.ID, Data: raw}))
		job, err := s.claimJob(ctx)
		require.NoError(t, err)
		wg.Go(func() {
			_, actionErr := s.petTurn(ctx, c, job, parsePetCommand(strings.TrimPrefix(command, "群宠 ")))
			if actionErr != nil {
				t.Error(actionErr)
			}
		})
	}
	wg.Wait()
	scene, err := s.petTurn(ctx, c, Job{GroupID: "group", CreatedAt: time.Now()}, parsePetCommand("查看"))
	require.NoError(t, err)
	require.Equal(t, "棒球外套", scene.state.Outfit["上衣"])
	require.Equal(t, "工装裤", scene.state.Outfit["裤子"])
}
