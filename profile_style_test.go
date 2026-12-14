package main

import "testing"

func TestProfileStyleLayoutCompatibility(t *testing.T) {
	f := newChatActionFixture(t)
	owner, _ := f.signup("sample_owner", "")
	visitor, _ := f.signup("guest", "")
	var p profileInfo
	f.request("GET", "/v1/me", owner, nil, 200, &p)
	if p.AvatarRadius != 46 || p.CoverRadius != 36 || p.NameFont != 0 {
		t.Fatal(p)
	}
	op := "/v1/me/profile/layout"
	f.request("PUT", op, owner, map[string]int{"avatar_radius": 47}, 400, nil)
	f.request("PUT", op, owner, map[string]int{"avatar_radius": 0, "cover_radius": 12, "name_font": 1, "username_font": 2, "username_contrast": 1}, 200, nil)
	f.request("PUT", op, owner, map[string]float64{"avatar_x": .5, "avatar_y": .35, "name_x": .5, "name_y": .67, "username_x": .5, "username_y": .8}, 200, nil)
	f.request("PUT", op, owner, map[string]int{"cover_radius": 8}, 200, nil)
	p = profileInfo{}
	f.request("GET", "/v1/users/sample_owner", visitor, nil, 200, &p)
	if p.AvatarRadius != 0 || p.CoverRadius != 8 || p.NameFont != 1 || p.UsernameFont != 2 || p.UsernameContrast != 1 || p.AvatarY == nil || *p.AvatarY != .35 {
		t.Fatal(p)
	}
	f.request("PUT", "/v1/me/username", owner, map[string]string{"username": "new_owner"}, 200, nil)
	p = profileInfo{}
	f.request("GET", "/v1/users/new_owner", visitor, nil, 200, &p)
	if p.AvatarRadius != 0 || p.CoverRadius != 8 || p.NameFont != 1 {
		t.Fatal("style lost after rename", p)
	}
}
