package server

import "time"

// clock 记一轮回答用了多久、其中想了多久。等你同意、等你回答的时间都不算。
// “想”是从开始、或者上一个工具做完算起，到开始出字或开始用下一个工具为止，各段加起来。
type clock struct {
	from   time.Time // 这一轮从什么时候开始；零值表示不计时
	end    time.Time // 什么时候结束的，还在答是零值
	since  time.Time // 从什么时候开始等你，没在等是零值
	waited time.Duration

	think   time.Time // 从什么时候开始想，没在想是零值
	resume  bool      // 开始等你的时候正在想，等完接着算
	thought time.Duration
}

// pace 是一轮回答里和计时有关的几样，每次变化前后各取一次来比。
type pace struct {
	text, tools          int
	using, waiting, over bool
}

func paceOf(v *RunView) pace {
	p := pace{text: len(v.Text), tools: len(v.Tools), waiting: v.Approval != nil || v.Question != nil, over: v.State != "running"}
	for _, t := range v.Tools {
		p.using = p.using || !t.Done
	}
	return p
}

func startClock(now time.Time) clock { return clock{from: now, think: now} }

// tick 按这一次变化记账。
func (k *clock) tick(was, is pace, now time.Time) {
	if k.from.IsZero() || was.over {
		return
	}
	if is.over {
		k.end = now
	}
	stop := func() bool {
		on := !k.think.IsZero()
		if on {
			k.thought += now.Sub(k.think)
			k.think = time.Time{}
		}
		return on
	}
	if is.waiting && !was.waiting {
		k.since, k.resume = now, stop()
	}
	if was.waiting && !is.waiting {
		k.waited += now.Sub(k.since)
		k.since = time.Time{}
		if k.resume {
			k.think = now
		}
	}
	switch {
	case is.over, is.text != was.text, is.tools > was.tools:
		stop()
		k.resume = false
	case was.using && !is.using:
		if k.resume = is.waiting; !is.waiting {
			k.think = now
		}
	}
}

// elapsed 是到 now 为止用了多久；已经结束的算到结束那一刻，收尾和重新打开用掉的不算。
func (k *clock) elapsed(now time.Time) time.Duration {
	if k.from.IsZero() {
		return 0
	}
	if !k.end.IsZero() {
		now = k.end
	}
	d := now.Sub(k.from) - k.waited
	if !k.since.IsZero() {
		d -= now.Sub(k.since)
	}
	return max(d, 0)
}
