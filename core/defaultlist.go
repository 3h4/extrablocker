package core

// The list a new installation starts with when there is nothing to import: the
// endless feeds that keep people up at night. Messages, work tools and news are left
// out on purpose, since a first list that breaks those gets turned off.

// DefaultListName is the name the first list is given. The app and the command show it in
// the language in use, as long as nobody has renamed the list.
const DefaultListName = "Addictive sites"

// DefaultBlocks are concrete names only. Each covers its subdomains.
var DefaultBlocks = []string{
	"youtube.com", "youtu.be",
	"instagram.com",
	"facebook.com", "fb.com",
	"tiktok.com", "tiktokv.com", // the TikTok app talks to tiktokv.com
	"x.com", "twitter.com",
	"reddit.com",
	"snapchat.com",
	"threads.net", "threads.com",
	"linkedin.com", "lnkd.in",
	"twitch.tv",
	"pinterest.com",
}

// DefaultList blocks DefaultBlocks all week except Sunday 15:00 to 17:00.
func DefaultList(id string) List {
	l := NewList(id, DefaultListName, PaletteColor(0))
	l.Blocks = append([]string{}, DefaultBlocks...)
	l.Schedule = []Period{
		{Days: []int{1, 2, 3, 4, 5, 6}, Start: 0, End: 1440},
		{Days: []int{0}, Start: 0, End: 15 * 60},
		{Days: []int{0}, Start: 17 * 60, End: 1440},
	}
	return l
}
