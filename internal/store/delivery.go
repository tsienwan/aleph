package store

import (
	"errors"
	"maps"
	"strconv"
	"time"
)

// TaskOwner 关联授权和下载时刻，不能只凭任务编号认人。
type TaskOwner struct {
	Grant       string `json:"grant"`
	Created     int64  `json:"created,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Delivery 在发送前落盘。只留查询回执、恢复命名计划所需的信息，不留下载地址、种子和令牌。
type Delivery struct {
	Key        string    `json:"key"`
	Connection string    `json:"connection"`
	Owner      TaskOwner `json:"owner"`
	Title      string    `json:"title"`
	Folder     string    `json:"folder"`
	At         int64     `json:"at"`
	Plan       *Plan     `json:"plan,omitempty"`
}

func (n *News) Deliveries() map[string]Delivery {
	n.mu.Lock()
	defer n.mu.Unlock()
	return maps.Clone(n.s.Deliveries)
}

// Charge 不依赖网盘任务编号，清理任务、换连接或忽略待核对项均不返还名额。
type Charge struct {
	Grant       string `json:"grant"`
	At          int64  `json:"at"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

func (n *News) Charges() map[string]Charge {
	n.mu.Lock()
	defer n.mu.Unlock()
	return maps.Clone(n.s.Charges)
}

func (n *News) BeginDelivery(d Delivery) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, exists := n.s.Deliveries[d.Key]; exists || len(n.s.Deliveries) >= 128 {
		return errors.New("请先核对尚未收到回执的下载")
	}
	n.s.Deliveries[d.Key] = d
	maps.DeleteFunc(n.s.Charges, func(_ string, c Charge) bool { return c.At <= time.Now().Add(-time.Hour).Unix() })
	if d.Owner.Grant != "" {
		n.s.Charges[d.Key] = Charge{d.Owner.Grant, d.At, d.Owner.Fingerprint}
	}
	if err := n.save(); err != nil {
		delete(n.s.Charges, d.Key)
		delete(n.s.Deliveries, d.Key)
		return err
	}
	return nil
}

// FinishDelivery 一次落盘写入任务归属、命名计划并移除待查记录。没有任务编号时只移除待查记录。
func (n *News) FinishDelivery(key string, id, created int64, receipted bool) error {
	return n.finish(key, id, created, id == 0, receipted)
}

// DismissDelivery 只忽略待核对项，不能当作下载端明确拒收。
func (n *News) DismissDelivery(key string) error { return n.finish(key, 0, 0, false, false) }

func (n *News) finish(key string, id, created int64, refund, receipted bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	d, ok := n.s.Deliveries[key]
	if !ok {
		return nil
	}
	prev := n.s
	n.s.Deliveries = maps.Clone(prev.Deliveries)
	delete(n.s.Deliveries, key)
	if refund {
		n.s.Charges = maps.Clone(prev.Charges)
		delete(n.s.Charges, key)
	}
	if id > 0 {
		n.s.Names = maps.Clone(prev.Names)
		n.s.Origins = maps.Clone(prev.Origins)
		n.s.Agent = maps.Clone(prev.Agent)
		n.s.Owners = maps.Clone(prev.Owners)
		n.s.Plans = maps.Clone(prev.Plans)
		d.Owner.Created = created
		n.nameTasks(d.Connection, []int64{id}, d.Title, d.Owner, d.At)
		if d.Plan != nil {
			p := *d.Plan
			p.Created = created
			if receipted {
				p.ReceiptID, p.ReceiptDst = key, d.Folder
			}
			n.setPlan(id, p)
		} else {
			delete(n.s.Plans, strconv.FormatInt(id, 10))
		}
	}
	if err := n.save(); err != nil {
		n.s = prev
		return err
	}
	return nil
}
