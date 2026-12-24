package main

type theme struct {
	Name         string
	bg, band     rgba // panel, and the tint of the lighter strips (alpha = strength)
	text, soft   rgba
	edge         rgba // outline that keeps text readable over a game
	accent, ink  rgba // badge and graph line, and the letter on the badge
	fill         rgba // under the graph
	hotLine, hot rgba // frame-time spikes
	track, bar   rgba // meters
	other        rgba // other apps' VRAM
	warn         rgba // a maxed-out reading
	strong       rgba // set while drawing: a brighter strip
}

func hex(v uint32, a float64) rgba {
	return rgba{float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255), a}
}

func dark(name string, bg, band, text, soft, accent, ink, fill, hotLine, hot, track, bar, other, warn uint32) theme {
	return theme{Name: name, bg: hex(bg, 1), band: hex(band, .11), text: hex(text, 1), soft: hex(soft, 1), edge: rgba{16, 16, 20, .85},
		accent: hex(accent, 1), ink: hex(ink, 1), fill: hex(fill, .93), hotLine: hex(hotLine, 1), hot: hex(hot, .93), track: hex(track, .85), bar: hex(bar, 1), other: hex(other, 1), warn: hex(warn, 1)}
}

func light(name string, bg, band, text, soft, accent, ink, fill, hotLine, hot, track, bar, other, warn uint32) theme {
	t := dark(name, bg, band, text, soft, accent, ink, fill, hotLine, hot, track, bar, other, warn)
	t.edge = hex(bg, .8)
	t.band.a = .09
	return t
}

var themes = []theme{
	//               panel     strips    text      labels    accent    badge C   graph     spike ln  spike     track     bars      other     warning
	dark("Classic", 0x1A1A1E, 0xFFFFFF, 0xFFFFFF, 0xECECEE, 0xFFC12C, 0x23160A, 0x7A4216, 0xFFB8B2, 0xB25454, 0x807064, 0xFFFFFF, 0xB2B0AE, 0xFFDE3C),
	dark("Midnight", 0x070B1C, 0x8FA8FF, 0xF2F5FF, 0xB9C5EA, 0x5B8CFF, 0x04081A, 0x1B2F6E, 0xFFA3C4, 0xA13A68, 0x35416B, 0x8FB0FF, 0x5A6CA8, 0xFFD166),
	dark("Stealth", 0x000000, 0xFFFFFF, 0xFFFFFF, 0xA8A8A8, 0xD8D8D8, 0x000000, 0x3A3A3A, 0xFFFFFF, 0x8A8A8A, 0x3D3D3D, 0xD8D8D8, 0x808080, 0xFFFFFF),
	light("Daylight", 0xF7F8FA, 0x1B2A4A, 0x12161F, 0x3E4656, 0x1668E3, 0xFFFFFF, 0xA9C8F7, 0xC81E3A, 0xF29AA6, 0xC3CAD6, 0x1668E3, 0x7F8DA3, 0xB3261E),
	light("Parchment", 0xF3E7CF, 0x5A3A12, 0x3A2612, 0x65482A, 0xA6521B, 0xFFF6E3, 0xDDAE7A, 0x9B1C1C, 0xD27868, 0xCDB68E, 0x7A4A20, 0xA68A62, 0xA31515),
	dark("Terminal", 0x020A04, 0x35FF7A, 0x7CFFA6, 0x3FD873, 0x22F066, 0x02140A, 0x0B5A28, 0xE8FF6B, 0x7F9A1C, 0x14522B, 0x22F066, 0x1E9A4A, 0xF4FF5C),
	dark("Crimson", 0x1C0508, 0xFF8A8A, 0xFFF3F2, 0xF0BFBC, 0xFF3B47, 0x220306, 0x74121B, 0xFFE08A, 0xC0781F, 0x6A2E33, 0xFF6A70, 0xA9545A, 0xFFD95A),
	dark("Ocean", 0x04191F, 0x7FF0FF, 0xEFFDFF, 0xA9DCE3, 0x1FD1DE, 0x02181C, 0x0B5B69, 0xFFC09A, 0xB8623A, 0x23535C, 0x5CE6EE, 0x37909B, 0xFFD36B),
	dark("Sunset", 0x24101F, 0xFFB48A, 0xFFF6EF, 0xF3C9BB, 0xFF8A3D, 0x2A0F0A, 0x8E2F4C, 0xFFE66D, 0xE0702F, 0x6B4050, 0xFFA877, 0xB56A78, 0xFFEA70),
	dark("Forest", 0x0D1A10, 0xCFE8B0, 0xF6FAEC, 0xC6D6B2, 0x9CCB4B, 0x121F08, 0x3D6123, 0xFFC78A, 0xB06A2C, 0x4A5A3C, 0xB9DB7E, 0x7C9660, 0xFFD75E),
	dark("Ultraviolet", 0x14062B, 0xD9A6FF, 0xFCF5FF, 0xD8BDF2, 0xC24DFF, 0x1A0433, 0x561A96, 0x5CF2FF, 0x1F8FA8, 0x4D3370, 0xD58BFF, 0x8A5DB5, 0x5CF2FF),
}

func themeByName(n string) theme {
	for _, t := range themes {
		if t.Name == n {
			return t
		}
	}
	return themes[0]
}

// second is the colour of a second line on the same graph.
func (t theme) second() rgba {
	if t.Name == "Stealth" { // its spike colour is too close to its accent
		return t.other
	}
	return t.hotLine
}
