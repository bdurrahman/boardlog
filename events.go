package main

import (
	"regexp"
)

// Event is a line in which the board says that something went wrong, put in plain words.
type Event struct {
	EN string `json:"en"`
	TR string `json:"tr"`
}

var known = []struct {
	re *regexp.Regexp
	Event
}{
	{regexp.MustCompile(`(?i)brownout detector was triggered|\(BROWN_?OUT\w*\)|RTCWDT_BROWN_OUT`), Event{"The supply voltage dropped too low. Try a shorter cable or a stronger power supply.", "Besleme gerilimi fazla düştü. Daha kısa bir kablo ya da daha güçlü bir besleme dene."}},
	{regexp.MustCompile(`(?i)stack canary|stack overflow|stack smashing`), Event{"Stack overflow: a task used more memory than it was given.", "Yığın taştı: bir görev kendisine ayrılandan fazla bellek kullandı."}},
	{regexp.MustCompile(`LoadProhibited|StoreProhibited|InstrFetchProhibited|LoadStoreAlignment`), Event{"Crash: the code used an address it should not touch, often a null or freed pointer.", "Çökme: kod dokunmaması gereken bir adresi kullandı. Çoğunlukla boş ya da silinmiş bir işaretçidir."}},
	{regexp.MustCompile(`IntegerDivideByZero`), Event{"Crash: division by zero.", "Çökme: sıfıra bölme."}},
	{regexp.MustCompile(`(?i)interrupt wdt timeout|task watchdog got triggered|soft wdt reset|\(\w*WDT\w*\)|rst cause:4`), Event{"Watchdog: the code was stuck in one place for too long.", "Bekçi zamanlayıcı: kod bir yerde fazla uzun takılı kaldı."}},
	{regexp.MustCompile(`(?i)corrupt heap|heap corruption`), Event{"The heap is damaged: something wrote past the end of its memory.", "Bellek bozuldu: bir şey kendi alanının dışına yazdı."}},
	{regexp.MustCompile(`(?i)assert(ion)? failed|abort\(\) was called`), Event{"The program stopped itself because a check failed.", "Bir denetim başarısız olduğu için program kendini durdurdu."}},
	{regexp.MustCompile(`(?i)guru meditation error|hard ?fault|bus ?fault|usage ?fault|zephyr fatal error|^Exception \(\d+\)|kernel panic`), Event{"The program crashed.", "Program çöktü."}},
	{regexp.MustCompile(`rst:0x[0-9a-fA-F]+ \(|rst cause:\d`), Event{"The board restarted.", "Kart yeniden başladı."}},
}

func findEvent(line string) *Event {
	for i := range known {
		if known[i].re.MatchString(line) {
			return &known[i].Event
		}
	}
	return nil
}
