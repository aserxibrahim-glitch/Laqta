package games

import (
	"testing"

	"laqta/internal/config"
	"laqta/internal/win"
)

func TestIdentify(t *testing.T) {
	desc := func(p string) string {
		if Exe(p) == "sekiro.exe" {
			return "Sekiro™: Shadows Die Twice"
		}
		return ""
	}
	rules := map[string]config.GameRule{"vlc.exe": {IsGame: true}, "badgame.exe": {Ignore: true}, "start_protected_game.exe": {Ignore: true}, "cs2.exe": {Name: "CS2"}}
	for _, c := range []struct {
		w    win.Window
		name string
		ok   bool
	}{
		{win.Window{Path: `D:\SteamLibrary\steamapps\common\Hollow Knight\hollow_knight.exe`}, "Hollow Knight", true},
		{win.Window{Path: `C:\Program Files (x86)\Steam\steamapps\common\wallpaper_engine\wallpaper64.exe`, Fullscreen: true}, "", false},
		{win.Window{Path: `D:\SteamLibrary\steamapps\common\OMORI\OMORI.exe`}, "OMORI", true},
		{win.Window{Path: `C:\Riot Games\VALORANT\live\ShooterGame\Binaries\Win64\VALORANT-Win64-Shipping.exe`}, "VALORANT", true},
		{win.Window{Path: `C:\Riot Games\Riot Client\RiotClientServices.exe`}, "", false},
		{win.Window{Path: `C:\Program Files\Epic Games\RocketLeague\Binaries\Win64\RocketLeague.exe`}, "Rocket League", true},
		{win.Window{Path: `C:\Program Files (x86)\Epic Games\Launcher\Portal\x.exe`}, "", false},
		{win.Window{Path: `C:\jre\bin\javaw.exe`, Title: "Minecraft* 1.21.4 - Singleplayer"}, "Minecraft", true},
		{win.Window{Path: `C:\jre\bin\javaw.exe`, Title: "Minecraft Launcher"}, "", false},
		{win.Window{Path: `C:\Program Files\Google\Chrome\chrome.exe`, Fullscreen: true}, "", false},
		{win.Window{Path: `E:\g\sekiro.exe`, Fullscreen: true}, "Sekiro Shadows Die Twice", true},
		{win.Window{Path: `E:\g\sekiro.exe`}, "", false},
		{win.Window{Path: `C:\VLC\vlc.exe`, Title: "VLC"}, "VLC", true},
		{win.Window{Path: `C:\x\badgame.exe`, Fullscreen: true}, "", false},
		{win.Window{Path: `C:\x\cs2.exe`}, "CS2", true},
		{win.Window{Path: `C:\Windows\System32\LogonUI2.exe`, Fullscreen: true}, "", false},
		{win.Window{Path: `D:\steamapps\common\Rematch\start_protected_game.exe`}, "Rematch", true},
		{win.Window{}, "", false},
	} {
		n, ok := Identify(c.w, rules, desc)
		if ok != c.ok || ok && n != c.name {
			t.Errorf("%s: got %q,%v want %q,%v", c.w.Path, n, ok, c.name, c.ok)
		}
	}
}

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{"NieR:Automata™": "NieR Automata", "con": "_con", "...": "Game", "a/b\\c": "a b c", "لعبة": "لعبة"} {
		if got := FolderName(in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}
