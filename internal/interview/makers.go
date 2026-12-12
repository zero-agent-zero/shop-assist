package interview

import (
	"shop-assist/internal/builder"
)

// The groups below offer only what the shops' brand filters list: no product
// search is made for them, so they cost no AI check. Each table is in the
// order the chips show, the makers most often seen in the shops first.
const (
	groupGraphics = "graphics"
	groupPower    = "power"
	groupCase     = "case"
	groupCooler   = "cooler"
)

// listOnly marks the groups read from brand filters alone.
var listOnly = map[string]bool{groupGraphics: true, groupPower: true, groupCase: true, groupCooler: true}

// chipMakers are filter entries of graphics cards that name the chip, which
// the visitor chooses separately.
var chipMakers = []string{"amd", "intel", "nvidia"}

// "گیگابایت" alone is the size unit, so in Persian only the part's name
// followed by it names Gigabyte.
func gigabyteOf(part string) brand {
	return maker("gigabyte", "Gigabyte", "gigabyte", "aorus", part+" گیگابایت")
}

var (
	makerXFX        = maker("xfx", "XFX", "xfx", "ایکس اف ایکس")
	makerZotac      = maker("zotac", "ZOTAC", "zotac", "زوتک")
	makerPalit      = maker("palit", "Palit", "palit", "پالیت")
	makerInno3D     = maker("inno3d", "INNO3D", "inno3d", "اینو تیری دی")
	makerSapphire   = maker("sapphire", "Sapphire", "sapphire", "سافایر")
	makerAFox       = maker("afox", "AFox", "afox", "ای فاکس")
	makerTurboChip  = maker("turbochip", "Turbo Chip", "turbo chip", "turbochip", "توربو چیپ")
	makerFSP        = maker("fsp", "FSP", "fsp", "اف اس پی")
	makerNova       = maker("nova", "Nova", "nova", "نوا")
	makerAwest      = maker("awest", "AWEST", "awest", "avest", "اوست")
	makerEVGA       = maker("evga", "EVGA", "evga", "ایی وی جی ای")
	makerTaba       = maker("taba", "Taba", "taba electronic", "تابا")
	makerThermaltk  = maker("thermaltake", "Thermaltake", "thermaltake", "ترمالتیک")
	makerTSCO       = maker("tsco", "TSCO", "tsco", "تسکو")
	makerDeepCool   = maker("deepcool", "DeepCool", "deepcool", "دیپ کول")
	makerRaidmax    = maker("raidmax", "Raidmax", "raidmax", "ریدمکس")
	makerSeasonic   = maker("seasonic", "Seasonic", "seasonic", "sea sonic", "سی سونیک")
	makerSilverstn  = maker("silverstone", "SilverStone", "silverstone", "سیلوراستون", "سیلور استون")
	makerLianLi     = maker("lianli", "Lian Li", "lian li", "lian-li", "لیان لی")
	makerMercury    = maker("mercury", "Mercury", "mercury", "مرکوری")
	makerNext       = maker("next", "NEXT", "نکست")
	makerHatron     = maker("hatron", "Hatron", "hatron", "هترون")
	makerCoolerM    = maker("coolermaster", "Cooler Master", "cooler master", "coolermaster", "کولر مستر")
	makerGamdias    = maker("gamdias", "GAMDIAS", "gamdias", "گیم دیاس")
	makerGameMax    = maker("gamemax", "GameMax", "gamemax", "game max", "گیم مکس")
	makerHuntkey    = maker("huntkey", "Huntkey", "huntkey", "هانت کی")
	makerZumex      = maker("zumex", "Zumex", "zumex", "زومکس")
	makerThunderobt = maker("thunderobot", "Thunderobot", "thunderobot", "تاندربات")
	makerDarkFlash  = maker("darkflash", "DarkFlash", "darkflash", "دارک فلش")
	makerLogikey    = maker("logikey", "Logikey", "logikey", "لاجی کی")
	makerLovingCool = maker("lovingcool", "LovingCool", "lovingcool", "لاوینگ کول")
	makerHYTE       = maker("hyte", "HYTE", "hyte", "هایت")
	makerCougar     = maker("cougar", "Cougar", "cougar", "کوگر")
	makerRazer      = maker("razer", "Razer", "razer", "ریزر")
	makerITCO       = maker("itco", "ITCO", "itco", "آی تی کو")
	makerTwisted    = maker("twistedminds", "Twisted Minds", "twisted minds", "تویستد مایندز")
	makerRedragon   = maker("redragon", "Redragon", "redragon", "ردراگون")
	makerEverCool   = maker("evercool", "EverCool", "evercool", "اورکول")
	makerMontech    = maker("montech", "Montech", "montech", "مونتک")
	makerALSEYE     = maker("alseye", "ALSEYE", "alseye", "آلسی")
	makerEKWB       = maker("ekwb", "EKWB", "ekwb", "ای کی دبلیو بی")
	makerThermalrt  = maker("thermalright", "Thermalright", "thermalright", "ترمالرایت")
	makerDelta      = maker("delta", "Delta", "delta", "دلتا")
	makerDNet       = maker("dnet", "D-Net", "d-net", "دی-نت")
	makerRaspberry  = maker("raspberrypi", "Raspberry Pi", "raspberry pi", "رزبری پای")
	makerRoyal      = maker("royal", "Royal", "royal", "رویال")
	makerMemo       = maker("memo", "Memo", "memo", "ممو")
	makerPCCooler   = maker("pccooler", "PCCooler", "pccooler", "پی سی کولر")
	makerPNet       = maker("pnet", "P-Net", "p-net", "پی نت")
	makerKZ         = maker("kz", "KZ", "kz", "کی زد")
	makerUcom       = maker("ucom", "Ucom", "ucom", "یوکام")
	// A cooler's title names Intel or AMD sockets whoever made it, so only
	// their own coolers' names count.
	makerStockIntel = maker("intel", "Intel", "خنک کننده اینتل", "خنک کننده پردازنده اینتل", "intel laminar")
	makerStockAMD   = maker("amd", "AMD", "خنک کننده ای ام دی", "خنک کننده پردازنده ای ام دی", "wraith")
)

func init() {
	brandGroups = append(brandGroups, groupGraphics, groupPower, groupCase, groupCooler)
	groupSlot[groupGraphics] = builder.Graphics
	groupSlot[groupPower] = builder.Power
	groupSlot[groupCase] = builder.Case
	groupSlot[groupCooler] = builder.Cooler

	brandTable[groupGraphics] = []brand{brandASUS, gigabyteOf("گرافیک"), brandMSI, makerZotac, makerPalit, makerSapphire,
		makerXFX, brandPNY, brandASRock, makerInno3D, brandBiostar, makerARKTEK, makerAFox, makerTurboChip}
	brandTable[groupPower] = []brand{makerGreen, makerDeepCool, makerCoolerM, brandASUS, brandMSI, makerAwest, makerFSP,
		brandCorsair, gigabyteOf("پاور"), makerTSCO, makerHatron, brandFater, makerMasterT, makerThermaltk, makerGamdias,
		makerGameMax, brandADATA, makerSeasonic, makerSilverstn, makerLianLi, brandASRock, makerRaidmax, makerEVGA, makerHuntkey,
		makerNova, makerTaba, makerMercury, makerNext, makerDell, makerZumex}
	brandTable[groupCase] = []brand{makerGreen, makerDeepCool, makerAwest, makerCoolerM, makerMasterT, brandASUS, brandMSI,
		makerGameMax, makerTSCO, brandFater, makerNZXT, makerLianLi, brandCorsair, makerGamdias, gigabyteOf("کیس"),
		makerLogikey, makerDarkFlash, makerRedragon, makerThermaltk, brandADATA, makerSilverstn, makerHYTE, makerMontech,
		makerCougar, makerFSP, makerNova, makerHuntkey, makerLovingCool, makerThunderobt, makerEverCool, makerRazer, makerITCO,
		makerTwisted, makerHP}
	brandTable[groupCooler] = []brand{makerDeepCool, makerCoolerM, makerGreen, makerThermalrt, makerThermaltk, brandASUS,
		brandMSI, makerAwest, makerMasterT, makerGameMax, makerNZXT, makerLianLi, brandCorsair, makerGamdias, gigabyteOf("خنک کننده"),
		makerTSCO, brandFater, makerDarkFlash, makerRedragon, makerLogikey, makerLovingCool, brandADATA, makerSilverstn,
		makerEKWB, makerPCCooler, makerALSEYE, makerStockIntel, makerStockAMD, makerHuntkey, makerUcom, makerMemo, makerDelta,
		makerDNet, makerRaspberry, makerRoyal, makerPNet, makerKZ}
}
