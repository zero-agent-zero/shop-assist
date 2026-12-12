package interview

import (
	"slices"
	"strings"

	"shop-assist/internal/shop"
)

// Makers the shops' brand filters list (collected 2026-12-11), beyond those
// named in titles.go, and a few more sold elsewhere. Words are padded in
// matching, so a short one never matches inside another word.
func maker(id, name string, words ...string) brand {
	for i, w := range words {
		words[i] = " " + w + " "
	}
	return brand{id, name, words}
}

var (
	makerARKTEK    = maker("arktek", "ARKTEK", "arktek", "آرک تک")
	makerNZXT      = maker("nzxt", "NZXT", "nzxt", "ان زی ایکس تی")
	makerIBM       = maker("ibm", "IBM", "ibm", "آی بی ام")
	makerAddlink   = maker("addlink", "addlink", "addlink", "addlik", "ادلینک")
	makerHynix     = maker("skhynix", "SK hynix", "hynix", "هاینیکس")
	makerElpida    = maker("elpida", "Elpida", "elpida", "الپیدا")
	makerOscoo     = maker("oscoo", "Oscoo", "oscoo", "اوسکو")
	makerHPE       = maker("hpe", "HPE", "hpe", "اچ پی ای")
	makerHP        = maker("hp", "HP", "hp", "اچ پی")
	makerJuhor     = maker("juhor", "Juhor", "juhor", "جوهور")
	makerRAmos     = maker("ramos", "RAmos", "ramos", "راموس")
	makerZeppelin  = maker("zeppelin", "Zeppelin", "zeppelin", "زپلین")
	makerCentaur   = maker("centaur", "Centaur", "centaur", "سنتور")
	makerFadak     = maker("fadak", "Fadak", "fadak", "fdk", "فدک")
	makerMicron    = maker("micron", "Micron", "micron", "میکرون")
	makerNanya     = maker("nanya", "Nanya", "nanya", "nania", "نانیا")
	makerHyperX    = maker("hyperx", "HyperX", "hyperx", "هایپرایکس")
	makerHikvision = maker("hikvision", "Hikvision", "hikvision", "هایک ویژن")
	makerVColor    = maker("vcolor", "V-Color", "v color", "v-color", "وی کالر")
	makerKlevv     = maker("klevv", "Klevv", "klevv", "کلو", "کِلِو")
	makerKimtigo   = maker("kimtigo", "Kimtigo", "kimtigo", "کیم تیگو")
	makerKingSpec  = maker("kingspec", "KingSpec", "kingspec", "کینگ اسپک")
	makerKingBank  = maker("kingbank", "KingBank", "kingbank", "کینگ بانک")
	makerGloway    = maker("gloway", "Gloway", "gloway", "گلووی")
	makerGudga     = maker("gudga", "Gudga", "gudga", "گودگا")
	makerGeil      = maker("geil", "GeIL", "geil", "گیل")
	makerAsgard    = maker("asgard", "Asgard", "asgard", "ازگارد")
	makerNeoForza  = maker("neoforza", "NeoForza", "neoforza", "نئوفورزا")
	makerLenovo    = maker("lenovo", "Lenovo", "lenovo", "لنوو")
	makerDell      = maker("dell", "Dell", "dell", "دل")
	makerApple     = maker("apple", "Apple", "apple", "اپل")
	makerGreen     = maker("green", "Green", "green", "گرین")
	makerMaya      = maker("maya", "Maya", "maya", "مایا")
	makerInnovers  = maker("innovers", "Innovers", "innovers", "اینورز")
	makerMasterT   = maker("mastertech", "Master Tech", "master tech", "مستر تک")
	makerEFK       = maker("efk", "EFK", "efk")
	makerZPlus     = maker("zplus", "ZPLUS", "zplus")
	makerUnivo     = maker("univo", "Univo", "univo")
	makerAvexir    = maker("avexir", "Avexir", "avexir")
	makerTimetec   = maker("timetec", "Timetec", "timetec")
	makerATech     = maker("atech", "A-Tech", "a-tech")
	makerOWC       = maker("owc", "OWC", "owc")
	makerNemix     = maker("nemix", "Nemix", "nemix")
	makerGigastone = maker("gigastone", "Gigastone", "gigastone")
	// "گیگابایت" is also the size unit, so only the Latin names count here.
	makerAorus     = maker("gigabyte", "Gigabyte", "gigabyte", "aorus")
	makerIntel     = maker("intel", "Intel", "intel", "اینتل")
	makerOrico     = maker("orico", "Orico", "orico", "اوریکو")
	makerXEnergy   = maker("xenergy", "X-Energy", "x-energy", "xenergy", "ایکس انرژی")
	makerTrueByte  = maker("truebyte", "TRUEBYTE", "truebyte", "تروبایت")
	makerGHT       = maker("ght", "GHT", "ght", "جی اچ تی")
	makerDahua     = maker("dahua", "Dahua", "dahua", "داهوا")
	makerDataPlus  = maker("dataplus", "Data Plus", "data plus", "دیتا پلاس")
	makerRodato    = maker("rodato", "Rodato", "rodato", "روداتو")
	makerSanDisk   = maker("sandisk", "SanDisk", "sandisk", "سن دیسک")
	makerShark     = maker("shark", "Shark", "shark", "شارک")
	makerFanxiang  = maker("fanxiang", "Fanxiang", "fanxiang", "فانشیانگ")
	makerPhilips   = maker("philips", "Philips", "philips", "فیلیپس")
	makerSonic     = maker("microsonic", "Microsonic", "microsonic", "میکروسونیک")
	makerNexa      = maker("nexa", "Nexa", "nexa", "نکسا")
	makerHyundai   = maker("hyundai", "Hyundai", "hyundai", "هیوندای")
	makerVerbatim  = maker("verbatim", "Verbatim", "verbatim", "ورباتیم")
	makerVerity    = maker("verity", "Verity", "verity", "وریتی")
	makerWaveshare = maker("waveshare", "Waveshare", "waveshare", "ویوشیر")
	makerKodak     = maker("kodak", "Kodak", "kodak", "کداک")
	makerQueenTech = maker("queentech", "Queen Tech", "queen tech", "کوئین تک")
	makerGolden    = maker("goldenmemory", "Golden Memory", "golden memory", "گلدنمموری")
	makerYansen    = maker("yansen", "Yansen", "yansen", "یانسن")
	makerViccoman  = maker("viccoman", "Viccoman", "viccoman", "ویکومن")
	makerKingStar  = maker("kingstar", "King Star", "king star", "کینگ استار")
	makerValueTech = maker("valuetech", "Value Tech", "value tech", "ولیو تک")
	makerGalexbit  = maker("galexbit", "Galexbit", "galexbit", "گلکسبیت")
	makerDoubleM   = maker("doublem", "Double M", "double m", "دابل ام")
	makerPhison    = maker("phison", "Phison", "phison", "فیزون")
	makerHPI       = maker("hpi", "HPI", "hpi", "اچ پی آی")
	makerSolidigm  = maker("solidigm", "Solidigm", "solidigm", "سالیدایم")
	makerClexi     = maker("clexi", "Clexi", "clexi", "کلکسی")
	makerRaybod    = maker("raybod", "Raybod", "raybod", "رایبد")
	makerExAscend  = maker("exascend", "ExAscend", "exascend", "اگزاسند")
	makerTurbo     = maker("turbo", "Turbo", "توربو")
	makerBIWIN     = maker("biwin", "BIWIN", "biwin", "بیوین")
	makerEaget     = maker("eaget", "Eaget", "eaget", "ایگت")
	makerSabrent   = maker("sabrent", "Sabrent", "sabrent")
	makerEdiloca   = maker("ediloca", "Ediloca", "ediloca")
	makerArgham    = maker("rayanargham", "Rayan Argham", "rayanargham", "rayan argham", "رایان ارقام")
)

var moreBrands = map[string][]brand{
	groupBoard: {makerARKTEK, makerNZXT},
	groupMemory: {makerIBM, makerAddlink, makerHynix, makerElpida, makerOscoo, makerHPE, makerHP, brandTranscnd, makerJuhor,
		makerRAmos, makerZeppelin, makerCentaur, makerFadak, makerMicron, makerNanya, brandNetac, makerHyperX, brandHiksemi,
		makerHikvision, makerVColor, brandPNY, makerKlevv, makerKimtigo, makerKingSpec, makerKingBank, makerGloway, makerGudga,
		makerGeil, makerAsgard, brandBiostar, makerNeoForza, brandASUS, brandMSI, makerLenovo, makerDell, makerApple,
		makerGreen, makerMaya, makerInnovers, makerMasterT, makerEFK, makerZPlus, makerUnivo, makerAvexir, makerTimetec,
		makerATech, makerOWC, makerNemix, makerGigastone},
	groupSSD: {makerIBM, makerAddlink, makerHynix, brandMSI, makerOrico, makerOscoo, makerIntel, makerXEnergy, brandBiostar,
		makerTrueByte, makerGHT, makerDahua, makerDataPlus, makerRodato, makerSanDisk, makerShark, makerFanxiang, makerFadak,
		makerPhilips, makerLenovo, makerMaya, makerSonic, makerMicron, makerNexa, makerHikvision, makerHyundai, makerVerbatim,
		makerVerity, makerWaveshare, makerKodak, makerQueenTech, makerKlevv, makerKingSpec, brandKingmax, makerGolden,
		makerGudga, makerAorus, makerYansen, brandASUS, makerHP, makerViccoman, makerKingStar, makerValueTech, makerGeil,
		makerGalexbit, makerAsgard, makerDoubleM, makerPhison, makerHPI, makerSolidigm, makerClexi, makerRaybod, makerExAscend,
		makerTurbo, makerBIWIN, makerEaget, makerSabrent, makerEdiloca, brandAcer},
	groupHDD: {makerHPE, makerHP, makerArgham, makerDoubleM, makerOrico, makerHPI},
}

func init() {
	for group, more := range moreBrands {
		for _, b := range more {
			if !slices.ContainsFunc(brandTable[group], func(have brand) bool { return have.id == b.id }) {
				brandTable[group] = append(brandTable[group], b)
			}
		}
	}
}

// catchAll are the filter entries that name no maker.
var catchAll = []string{"miscellaneous", "other", "متفرقه"}

// listedBrand is the id of the group's brand a shop's filter entry names, ""
// for none; known is false when the entry names a maker not in the list.
func listedBrand(group string, b shop.Brand) (id string, known bool) {
	if slices.Contains(catchAll, strings.ToLower(strings.TrimSpace(b.Name))) {
		return "", true
	}
	name := strings.ToLower(strings.TrimSpace(b.Name))
	if group == groupGraphics && slices.Contains(chipMakers, name) {
		return "", true
	}
	if _, ok := groupBrand(group, name); ok {
		return name, true
	}
	id = brandOf(group, titleText(shop.Listing{Title: b.NameFa, TitleEn: b.Name}))
	return id, id != ""
}

// persianName is the brand's Persian spelling, "" when the list has none.
func persianName(b brand) string {
	for _, w := range b.words {
		// "<part> گیگابایت" only serves to tell Gigabyte from the size unit.
		if w = strings.TrimSpace(w); !isLatin(w) && !strings.HasSuffix(w, " گیگابایت") {
			return w
		}
	}
	return ""
}
