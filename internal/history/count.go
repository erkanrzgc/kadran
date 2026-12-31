package history

import (
	"time"

	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

const hourSeconds = 3600

// count, özetin mark'tan sonraki saniyelerini saatlere böler ve yeni işareti
// döner. Vekil yalnız son dakikayı bilir: kaçan saniyeler Covered'a girmez.
func count(t *proxydrv.Traffic, mark int64) ([]store.TrafficHour, int64) {
	end := t.At / 1000 // özet, içinde bulunulan bitmemiş saniyeyi içermez
	length := int64(len(t.Requests))
	if mark >= end+length {
		mark = 0 // saat ilerideyken yazılmış
	}
	var hours []store.TrafficHour
	next := mark
	for i, n := range t.Requests {
		at := end - length + int64(i)
		if at <= mark {
			continue
		}
		hour := at / hourSeconds * hourSeconds
		if len(hours) == 0 || hours[len(hours)-1].Hour != hour {
			hours = append(hours, store.TrafficHour{Hour: hour})
		}
		h := &hours[len(hours)-1]
		h.Requests += uint64(n)
		h.Errors += uint64(t.Errors[i])
		h.Covered++
		next = at
	}
	return hours, next
}

// Yavaş uygulama (K-219). Eşik "büyük"tür: p95 süre diliminin içinde tahmin
// edilir ve 5–10 sn dilimi tek bir 5,1 sn'lik yanıtta tam 10 sn verebilir.
const (
	slowLimit    = 10 * time.Second
	slowSamples  = 5
	slowMinutes  = 3
	calmMinutes  = 5
	quietMinutes = 30
)

type verdict int

const (
	hold verdict = iota
	raise
	clear
)

// streak, bir uygulamanın art arda gelen dakikaları.
type streak struct{ slow, calm, quiet int }

// next, bir dakikayı katar. Az istek gelen dakika ne yavaş ne normaldir; uzun
// sessizlik ise alarmı kapatır.
func (s *streak) next(t *proxydrv.Traffic) verdict {
	switch {
	case t.Timed < slowSamples:
		if s.quiet++; s.quiet >= quietMinutes {
			*s = streak{}
			return clear
		}
		return hold
	case t.P95Micro > slowLimit.Microseconds():
		s.slow, s.calm, s.quiet = s.slow+1, 0, 0
		if s.slow >= slowMinutes {
			return raise
		}
	default:
		s.slow, s.calm, s.quiet = 0, s.calm+1, 0
		if s.calm >= calmMinutes {
			s.calm = 0
			return clear
		}
	}
	return hold
}
