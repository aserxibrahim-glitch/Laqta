// Package games يعرف اللعبة الشغالة حاليًا ويعطيها اسم مرتب للمجلد.
package games

import (
	"regexp"
	"strings"

	"laqta/internal/config"
	"laqta/internal/win"
)

// Desktop اسم المجلد لما ما تكون داخل لعبة.
const Desktop = "Desktop"

// ألعاب اسم ملفها ما يوضح اسمها.
var known = map[string]string{
	"cs2.exe": "Counter-Strike 2", "csgo.exe": "Counter-Strike GO",
	"valorant-win64-shipping.exe": "VALORANT", "valorant.exe": "VALORANT",
	"league of legends.exe":             "League of Legends",
	"fortniteclient-win64-shipping.exe": "Fortnite",
	"r5apex.exe":                        "Apex Legends", "r5apex_dx12.exe": "Apex Legends",
	"overwatch.exe": "Overwatch", "rocketleague.exe": "Rocket League",
	"gta5.exe": "GTA V", "gta5_enhanced.exe": "GTA V", "gtavi.exe": "GTA VI", "rdr2.exe": "Red Dead Redemption 2",
	"robloxplayerbeta.exe": "Roblox", "minecraft.windows.exe": "Minecraft",
	"rainbowsix.exe": "Rainbow Six Siege", "rainbowsix_vulkan.exe": "Rainbow Six Siege", "rainbowsix_dx11.exe": "Rainbow Six Siege",
	"cod.exe": "Call of Duty", "cod24-cod.exe": "Call of Duty", "bf6.exe": "Battlefield 6", "bf2042.exe": "Battlefield 2042",
	"tslgame.exe": "PUBG", "genshinimpact.exe": "Genshin Impact", "zenlesszonezero.exe": "Zenless Zone Zero",
	"starrail.exe": "Honkai Star Rail", "client-win64-shipping.exe": "Wuthering Waves",
	"dota2.exe": "Dota 2", "eldenring.exe": "Elden Ring", "cyberpunk2077.exe": "Cyberpunk 2077",
	"marvel-win64-shipping.exe": "Marvel Rivals", "osu!.exe": "osu!", "warframe.x64.exe": "Warframe",
	"fivem.exe": "FiveM", "wow.exe": "World of Warcraft", "ffxiv_dx11.exe": "Final Fantasy XIV",
	"escapefromtarkov.exe": "Escape from Tarkov", "discovery.exe": "THE FINALS",
}

// مشغّلات الحماية من الغش: تفتح قبل اللعبة من نفس مجلدها، ومشتركة بين ألعاب كثيرة،
// فما تطلع في القائمة لحالها وما ينطبق عليها أي تعديل.
var helpers = map[string]bool{
	"start_protected_game.exe": true, "eac_launcher.exe": true, "easyanticheat_eos_setup.exe": true,
	"easyanticheat_setup.exe": true, "beservice.exe": true, "belauncher.exe": true, "crashreportclient.exe": true,
}

// برامج مو ألعاب حتى لو كانت ملء الشاشة.
var notGames = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`explorer chrome msedge msedgewebview2 firefox opera opera_gx brave vivaldi arc zen iexplore
		discord discordptb discordcanary steam steamwebhelper epicgameslauncher epicwebhelper riotclientservices riotclientux riotclient
		leagueclient leagueclientux leagueclientuxrender battle.net galaxyclient upc ubisoftconnect eadesktop ealauncher origin
		rockstargameslauncher launcher playnite.desktopapp playnite.fullscreenapp
		curseforge overwolf minecraftlauncher modrinth prismlauncher
		vlc mpc-hc64 mpc-hc mpc-be64 mpv potplayermini64 potplayermini wmplayer microsoft.media.player video.ui netflix stremio plex
		obs64 obs32 streamlabs medal laqta  nvcontainer nvidia_share  radeonsoftware
		code devenv idea64 pycharm64 webstorm64 rider64 sublime_text notepad notepad++ windowsterminal cmd powershell pwsh conhost
		spotify whatsapp whatsapp.root telegram slack teams ms-teams zoom claude chatgpt
		winword excel powerpnt outlook onenote acrobat acrord32 photoshop illustrator afterfx  resolve blender
		applicationframehost shellexperiencehost startmenuexperiencehost searchhost searchapp lockapp logonui taskmgr systemsettings
		dwm textinputhost screenclippinghost snippingtool photos wallpaper32 wallpaper64 wallpaperengine ui32 ui64 lively
		unity unityhub unrealeditor godot rpgmv`) {
		notGames[n+".exe"] = true
	}
	for _, n := range []string{"nvidia app.exe", "nvidia overlay.exe", "adobe premiere pro.exe", "riot client.exe"} {
		notGames[n] = true
	}
}

// مجلدات المتاجر: المجلد اللي بعدها هو اسم اللعبة.
var stores = []string{
	`\steamapps\common\`, `\epic games\`, `\riot games\`, `\xboxgames\`, `\gog galaxy\games\`, `\gog games\`,
	`\ea games\`, `\origin games\`, `\ubisoft game launcher\games\`, `\rockstar games\`, `\amazon games\library\`, `\battlestate games\`,
}

var storeSkip = map[string]bool{
	"launcher": true, "riot client": true, "wallpaper_engine": true, "steamvr": true, "steamworks shared": true,
	"directxredist": true, "blender": true, "obs studio": true, "aseprite": true, "rpg maker mv": true, "epic online services": true,
}

func Exe(path string) string {
	return strings.ToLower(path[strings.LastIndexAny(path, `\/`)+1:])
}

// Identify يرجع اسم اللعبة، أو false لو النافذة مو لعبة.
func Identify(w win.Window, rules map[string]config.GameRule, describe func(string) string) (string, bool) {
	exe := Exe(w.Path)
	if exe == "" {
		return "", false
	}
	rule, has := rules[exe]
	if helpers[exe] {
		rule, has = config.GameRule{}, false
	}
	if has && rule.Ignore {
		return "", false
	}
	name, ok := detect(w, exe, describe)
	if has && rule.IsGame && !ok {
		name, ok = nameFor(w, exe, describe), true
	}
	if ok && has && rule.Name != "" {
		name = rule.Name
	}
	return FolderName(name), ok
}

func detect(w win.Window, exe string, describe func(string) string) (string, bool) {
	if n, ok := known[exe]; ok {
		return n, true
	}
	if exe == "javaw.exe" || exe == "java.exe" { // ماينكرافت جافا بكل نسخه ومودّاته
		if strings.HasPrefix(w.Title, "Minecraft") && !strings.Contains(w.Title, "Launcher") {
			return "Minecraft", true
		}
		if !w.Fullscreen {
			return "", false
		}
	}
	if notGames[exe] {
		return "", false
	}
	low := strings.ToLower(strings.ReplaceAll(w.Path, "/", `\`))
	for _, st := range stores {
		if i := strings.Index(low, st); i >= 0 {
			rest := w.Path[i+len(st):]
			dir, _, inside := strings.Cut(strings.ReplaceAll(rest, "/", `\`), `\`)
			if !inside {
				continue
			}
			if storeSkip[strings.ToLower(dir)] {
				return "", false
			}
			return Pretty(dir), true
		}
	}
	if strings.HasPrefix(low, `c:\windows\`) {
		return "", false
	}
	if w.Fullscreen {
		return nameFor(w, exe, describe), true
	}
	return "", false
}

var genericName = regexp.MustCompile(`(?i)^(unity player|unityplayer|unreal engine|bootstrappackagedgame|game|electron|nw\.?js|java.*|openjdk.*|.*shipping.*)$`)

func nameFor(w win.Window, exe string, describe func(string) string) string {
	if d := strings.TrimSpace(describe(w.Path)); len(d) > 1 && !genericName.MatchString(d) {
		return d
	}
	if t := strings.TrimSpace(w.Title); t != "" && len([]rune(t)) <= 40 {
		return t
	}
	return Pretty(strings.TrimSuffix(exe, ".exe"))
}

var (
	camel   = regexp.MustCompile(`([a-z])([A-Z])`)
	suffix  = regexp.MustCompile(`(?i)[-_ ](win64|win32|x64|shipping|dx11|dx12|vulkan)\b`)
	marks   = strings.NewReplacer("™", "", "®", "", "©", "")
	invalid = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)
	spaces  = regexp.MustCompile(`\s+`)
)

// Pretty "HollowKnight_x64" → "Hollow Knight".
func Pretty(s string) string {
	s = suffix.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "_", " ")
	if !strings.Contains(s, " ") {
		s = camel.ReplaceAllString(s, "$1 $2")
	}
	if s == strings.ToLower(s) && s != "" {
		parts := strings.Fields(s)
		for i, p := range parts {
			r := []rune(p)
			parts[i] = strings.ToUpper(string(r[0])) + string(r[1:])
		}
		s = strings.Join(parts, " ")
	}
	return strings.TrimSpace(s)
}

// FolderName ينظف الاسم حتى يصلح اسم مجلد في ويندوز.
func FolderName(s string) string {
	s = invalid.ReplaceAllString(marks.Replace(s), " ")
	s = strings.Trim(spaces.ReplaceAllString(s, " "), " .")
	if r := []rune(s); len(r) > 60 {
		s = strings.Trim(string(r[:60]), " .")
	}
	if s == "" {
		return "Game"
	}
	switch b, _, _ := strings.Cut(strings.ToUpper(s), "."); b {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
		s = "_" + s
	}
	return s
}
