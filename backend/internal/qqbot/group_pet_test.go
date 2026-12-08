package qqbot

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPetNameAndControls(t *testing.T) {
	for _, call := range []string{"团子", "团团！", "团子，换上 白球鞋", "团团 喂食 草莓", "团子在吗"} {
		_, ok := petCall(call, "团子", "团团")
		require.True(t, ok)
	}
	for _, text := range []string{"我买了团子", "团子铺开门", "团"} {
		_, ok := petCall(text, "团子", "团团")
		require.False(t, ok)
	}
	for _, row := range petHomeKeyboard().Content.Rows {
		require.Len(t, row.Buttons, 2)
		for _, btn := range row.Buttons {
			cmd, arg := command(btn.Action.Data)
			require.Equal(t, "群宠", cmd)
			require.NotEqual(t, "聊天", parsePetCommand(arg).verb)
			require.Equal(t, 2, btn.Action.Type)
		}
	}
}

func TestPetWardrobeAndCooperativeTraining(t *testing.T) {
	now := time.Now()
	s := newPetState(now)
	p := PetProfile{Name: "团子", Food: "草莓"}
	apply := func(text, member string) bool {
		_, changed := petMutation(p, &s, parsePetCommand(text), member)
		return changed
	}
	require.True(t, apply("给你一颗草莓", "a"))
	require.Equal(t, 70, s.Full)
	require.Equal(t, 78, s.Mood)
	s.decay(now.Add(2 * time.Hour))
	require.Equal(t, 66, s.Full)
	require.False(t, apply("换上 红色卫衣 纪念领结", "a"))
	require.Empty(t, s.Outfit)
	for range 5 {
		require.True(t, apply("训练 握手", "a"))
	}
	require.False(t, s.Skills["握手"].learned())
	require.True(t, apply("训练 握手", "b"))
	require.True(t, apply("训练 握手", "c"))
	require.True(t, s.Skills["握手"].learned())
	require.True(t, apply("教口令 开工啦 握手", "a"))
	require.False(t, apply("赞同 开工啦", "a"))
	require.True(t, apply("赞同 开工啦", "b"))
	require.True(t, s.Tricks[0].Approved)
	require.True(t, apply("换上 红色卫衣 纪念领结 牛仔裤 白球鞋", "a"))
	require.True(t, apply("换上 蓝跑鞋", "b"))
	require.Equal(t, "红色卫衣", s.Outfit["上衣"])
	layer, err := petLayers(s.Outfit)
	require.NoError(t, err)
	_, _, _, head := layer.At(300, 100).RGBA()
	require.Zero(t, head)
	_, _, _, torso := layer.At(300, 340).RGBA()
	require.NotZero(t, torso)
	for _, slot := range petSlots {
		img, err := wardrobePhoto(availableGarments(s, slot))
		require.NoError(t, err)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(img))
		require.NoError(t, err)
		require.Positive(t, cfg.Width)
	}
}
