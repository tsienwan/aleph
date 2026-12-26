package store

import (
	"errors"
	"maps"
	"strconv"
	"time"
)

// TaskOwner 关联授权和下载时刻，不能只凭任务编号认人。
type TaskOwner struct {
	Grant       string        `json:"grant"`
	Created     int64         `json:"created,omitempty"`
	Fingerprint string        `json:"fingerprint,omitempty"`
	Card        *DownloadCard `json:"card,omitempty"`
}

// CardOrigin 只记实例与会话的组合摘要、发起这一轮的消息编号。没有可靠来源的下载不挂到聊天记录。
type CardOrigin struct {
	Scope string `json:"scope"`
	Turn  string `json:"turn"`
}

// DownloadCard 随回执从待核对记录一起转到任务归属，不能靠任务名或助手名找回。
// 不保存审批编号、候选、授权密钥或下载链接。
type DownloadCard struct {
	CardOrigin
	ID       string `json:"id"`
	Revision string `json:"revision"`
	At       int64  `json:"at"`
	Title    string `json:"title"`
	Source   string `json:"source"`
	Size     int64  `json:"size"`
	Folder   string `json:"folder"`
	Filename string `json:"filename,omitempty"`
}

// CardReceipt 的 Key 只供服务端核对未收到回执的投递。已收到回执时只认该任务及其原始创建时刻。
type CardReceipt struct {
	DownloadCard
	Grant, Key    string
	Task, Created int64
}

// CardReceipts 在同一把锁下取当前会话的两种记录，核对回执时不会漏掉或重复。
func (n *News) CardReceipts(connection, scope string) []CardReceipt {
	if connection == "" || scope == "" {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []CardReceipt
	for key, d := range n.s.Deliveries {
		if c := d.Owner.Card; c != nil && d.Connection == connection && c.Scope == scope {
			out = append(out, CardReceipt{DownloadCard: *c, Grant: d.Owner.Grant, Key: key})
		}
	}
	for k, o := range n.s.Owners {
		if o.Card == nil || o.Card.Scope != scope || n.s.Origins[k] != connection || n.s.Agent[k] <= 0 {
			continue
		}
		if id, err := strconv.ParseInt(k, 10, 64); err == nil && id > 0 {
			out = append(out, CardReceipt{DownloadCard: *o.Card, Grant: o.Grant, Task: id, Created: o.Created})
		}
	}
	return out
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
