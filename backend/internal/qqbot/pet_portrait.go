package qqbot

import (
	"bytes"
	"embed"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// Each transparent layer uses the same 600px square and front-facing pose.
//
//go:embed pet_clothes/*.png
var petClothes embed.FS

type garment struct{ Name, Slot, File string }

var petWardrobe = []garment{
	{"牛仔裤", "裤子", "denim"}, {"工装裤", "裤子", "cargo"}, {"休闲短裤", "裤子", "shorts"},
	{"红色卫衣", "上衣", "hoodie"}, {"海军衫", "上衣", "sailor"}, {"棒球外套", "上衣", "varsity"},
	{"白球鞋", "鞋子", "sneaker"}, {"棕短靴", "鞋子", "boots"}, {"蓝跑鞋", "鞋子", "trainers"},
	{"金色围巾", "配饰", "scarf"}, {"纪念领结", "配饰", "bow"},
}

type PetFit struct {
	X     int `json:"x"`
	Y     int `json:"y"`
	Scale int `json:"scale"`
}

func (f PetFit) valid() bool {
	return f.Scale >= 65 && f.Scale <= 135 && f.X >= -20 && f.X <= 20 && f.Y >= -25 && f.Y <= 25
}

func garmentImage(g garment) (image.Image, error) {
	data, err := petClothes.ReadFile("pet_clothes/" + g.File + ".png")
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}

func petLayers(outfit map[string]string) (*image.RGBA, error) {
	layer := image.NewRGBA(image.Rect(0, 0, 600, 600))
	for _, g := range petWardrobe {
		if outfit[g.Slot] != g.Name {
			continue
		}
		img, err := garmentImage(g)
		if err != nil {
			return nil, err
		}
		draw.Draw(layer, layer.Bounds(), img, image.Point{}, draw.Over)
	}
	return layer, nil
}

func petPortrait(base []byte, outfit map[string]string, fit PetFit) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(base))
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, 600, 600))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	if len(outfit) > 0 {
		layer, err := petLayers(outfit)
		if err != nil {
			return nil, err
		}
		size := 6 * fit.Scale
		x, y := (600-size)/2+6*fit.X, (600-size)/2+6*fit.Y
		draw.CatmullRom.Scale(dst, image.Rect(x, y, x+size, y+size), layer, layer.Bounds(), draw.Over, nil)
	}
	var out bytes.Buffer
	err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90})
	return out.Bytes(), err
}
