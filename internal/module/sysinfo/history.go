package sysinfo

import (
	"strconv"
	"time"

	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

const (
	historySpan           = time.Hour
	historySampleInterval = 3 * time.Second
	historyCapacity       = int(historySpan/historySampleInterval) + 1
)

const (
	ptCPU uint16 = 1 << iota
	ptMemPercent
	ptLoad1
	ptNetUp
	ptNetDown
	ptNetSent
	ptNetRecv
	ptDiskRead
	ptDiskWrite
	ptDiskReadOps
	ptDiskWriteOps
	ptDiskLatency
	ptDiskReadLatency
	ptDiskWriteLatency
)

const (
	netValidUp uint8 = 1 << iota
	netValidDown
)

const (
	diskValidRead uint8 = 1 << iota
	diskValidWrite
	diskValidReadOps
	diskValidWriteOps
	diskValidLatency
	diskValidReadLatency
	diskValidWriteLatency
)

type compactNetwork struct {
	nameID uint16
	valid  uint8
	up     float64
	down   float64
	sent   uint64
	recv   uint64
}

type compactDiskIO struct {
	nameID       uint16
	valid        uint8
	read         float64
	write        float64
	readOps      float64
	writeOps     float64
	latency      float64
	readLatency  float64
	writeLatency float64
}

type compactPoint struct {
	ts               time.Time
	valid            uint16
	cpu              float64
	memPercent       float64
	load1            float64
	netUp            float64
	netDown          float64
	netSent          uint64
	netRecv          uint64
	diskRead         float64
	diskWrite        float64
	diskReadOps      float64
	diskWriteOps     float64
	diskLatency      float64
	diskReadLatency  float64
	diskWriteLatency float64
	netCount         uint8
	netInline        [4]compactNetwork
	netExtra         []compactNetwork
	diskCount        uint8
	diskInline       [2]compactDiskIO
	diskExtra        []compactDiskIO
}

type compactHistory struct {
	slots  [historyCapacity]compactPoint
	head   int
	count  int
	names  []string
	nameID map[string]uint16
}

func (h *compactHistory) internName(name string) uint16 {
	if h.nameID == nil {
		h.nameID = make(map[string]uint16, 8)
	}
	if id, ok := h.nameID[name]; ok {
		return id
	}
	if len(h.names) >= 65535 {
		return 0
	}
	id := uint16(len(h.names))
	h.names = append(h.names, name)
	h.nameID[name] = id
	return id
}

func (h *compactHistory) nameOf(id uint16) string {
	if int(id) < len(h.names) {
		return h.names[id]
	}
	return ""
}

func (h *compactHistory) push(point Point) {
	cutoff := point.TS.Add(-historySpan)
	for h.count > 0 && h.slots[h.head].ts.Before(cutoff) {
		h.slots[h.head] = compactPoint{}
		h.head = (h.head + 1) % historyCapacity
		h.count--
	}
	if h.count == historyCapacity {
		h.slots[h.head] = compactPoint{}
		h.head = (h.head + 1) % historyCapacity
		h.count--
	}
	idx := (h.head + h.count) % historyCapacity
	h.slots[idx] = h.pack(point)
	h.count++
}

func setOptF64(mask *uint16, bit uint16, src *float64, dst *float64) {
	if src != nil {
		*mask |= bit
		*dst = *src
	}
}

func setOptU64(mask *uint16, bit uint16, src *uint64, dst *uint64) {
	if src != nil {
		*mask |= bit
		*dst = *src
	}
}

func optF64(mask, bit uint16, val float64) *float64 {
	if mask&bit == 0 {
		return nil
	}
	v := val
	return &v
}

func optU64(mask, bit uint16, val uint64) *uint64 {
	if mask&bit == 0 {
		return nil
	}
	v := val
	return &v
}

func (h *compactHistory) pack(p Point) compactPoint {
	cp := compactPoint{ts: p.TS.UTC()}
	setOptF64(&cp.valid, ptCPU, p.CPU, &cp.cpu)
	setOptF64(&cp.valid, ptMemPercent, p.MemPercent, &cp.memPercent)
	setOptF64(&cp.valid, ptLoad1, p.Load1, &cp.load1)
	setOptF64(&cp.valid, ptNetUp, p.NetUp, &cp.netUp)
	setOptF64(&cp.valid, ptNetDown, p.NetDown, &cp.netDown)
	setOptU64(&cp.valid, ptNetSent, p.NetSent, &cp.netSent)
	setOptU64(&cp.valid, ptNetRecv, p.NetRecv, &cp.netRecv)
	setOptF64(&cp.valid, ptDiskRead, p.DiskRead, &cp.diskRead)
	setOptF64(&cp.valid, ptDiskWrite, p.DiskWrite, &cp.diskWrite)
	setOptF64(&cp.valid, ptDiskReadOps, p.DiskReadOps, &cp.diskReadOps)
	setOptF64(&cp.valid, ptDiskWriteOps, p.DiskWriteOps, &cp.diskWriteOps)
	setOptF64(&cp.valid, ptDiskLatency, p.DiskLatency, &cp.diskLatency)
	setOptF64(&cp.valid, ptDiskReadLatency, p.DiskReadLatency, &cp.diskReadLatency)
	setOptF64(&cp.valid, ptDiskWriteLatency, p.DiskWriteLatency, &cp.diskWriteLatency)

	for i, n := range p.Networks {
		cn := compactNetwork{
			nameID: h.internName(n.Name),
			sent:   n.Sent,
			recv:   n.Recv,
		}
		if n.Up != nil {
			cn.valid |= netValidUp
			cn.up = *n.Up
		}
		if n.Down != nil {
			cn.valid |= netValidDown
			cn.down = *n.Down
		}
		if i < len(cp.netInline) {
			cp.netInline[i] = cn
			cp.netCount++
		} else {
			cp.netExtra = append(cp.netExtra, cn)
		}
	}

	for i, d := range p.Disks {
		cd := compactDiskIO{nameID: h.internName(d.Name)}
		if d.Read != nil {
			cd.valid |= diskValidRead
			cd.read = *d.Read
		}
		if d.Write != nil {
			cd.valid |= diskValidWrite
			cd.write = *d.Write
		}
		if d.ReadOps != nil {
			cd.valid |= diskValidReadOps
			cd.readOps = *d.ReadOps
		}
		if d.WriteOps != nil {
			cd.valid |= diskValidWriteOps
			cd.writeOps = *d.WriteOps
		}
		if d.Latency != nil {
			cd.valid |= diskValidLatency
			cd.latency = *d.Latency
		}
		if d.ReadLatency != nil {
			cd.valid |= diskValidReadLatency
			cd.readLatency = *d.ReadLatency
		}
		if d.WriteLatency != nil {
			cd.valid |= diskValidWriteLatency
			cd.writeLatency = *d.WriteLatency
		}
		if i < len(cp.diskInline) {
			cp.diskInline[i] = cd
			cp.diskCount++
		} else {
			cp.diskExtra = append(cp.diskExtra, cd)
		}
	}
	return cp
}

func (h *compactHistory) unpack(cp compactPoint) Point {
	p := Point{
		TS:               cp.ts,
		CPU:              optF64(cp.valid, ptCPU, cp.cpu),
		MemPercent:       optF64(cp.valid, ptMemPercent, cp.memPercent),
		Load1:            optF64(cp.valid, ptLoad1, cp.load1),
		NetUp:            optF64(cp.valid, ptNetUp, cp.netUp),
		NetDown:          optF64(cp.valid, ptNetDown, cp.netDown),
		NetSent:          optU64(cp.valid, ptNetSent, cp.netSent),
		NetRecv:          optU64(cp.valid, ptNetRecv, cp.netRecv),
		DiskRead:         optF64(cp.valid, ptDiskRead, cp.diskRead),
		DiskWrite:        optF64(cp.valid, ptDiskWrite, cp.diskWrite),
		DiskReadOps:      optF64(cp.valid, ptDiskReadOps, cp.diskReadOps),
		DiskWriteOps:     optF64(cp.valid, ptDiskWriteOps, cp.diskWriteOps),
		DiskLatency:      optF64(cp.valid, ptDiskLatency, cp.diskLatency),
		DiskReadLatency:  optF64(cp.valid, ptDiskReadLatency, cp.diskReadLatency),
		DiskWriteLatency: optF64(cp.valid, ptDiskWriteLatency, cp.diskWriteLatency),
	}
	totalNets := int(cp.netCount) + len(cp.netExtra)
	if totalNets > 0 {
		p.Networks = make([]Network, 0, totalNets)
		unpackNet := func(cn compactNetwork) Network {
			net := Network{Name: h.nameOf(cn.nameID), Sent: cn.sent, Recv: cn.recv}
			if cn.valid&netValidUp != 0 {
				v := cn.up
				net.Up = &v
			}
			if cn.valid&netValidDown != 0 {
				v := cn.down
				net.Down = &v
			}
			return net
		}
		for i := 0; i < int(cp.netCount); i++ {
			p.Networks = append(p.Networks, unpackNet(cp.netInline[i]))
		}
		for _, cn := range cp.netExtra {
			p.Networks = append(p.Networks, unpackNet(cn))
		}
	} else {
		p.Networks = []Network{}
	}

	totalDisks := int(cp.diskCount) + len(cp.diskExtra)
	if totalDisks > 0 {
		p.Disks = make([]DiskIO, 0, totalDisks)
		unpackDisk := func(cd compactDiskIO) DiskIO {
			d := DiskIO{Name: h.nameOf(cd.nameID)}
			if cd.valid&diskValidRead != 0 {
				v := cd.read
				d.Read = &v
			}
			if cd.valid&diskValidWrite != 0 {
				v := cd.write
				d.Write = &v
			}
			if cd.valid&diskValidReadOps != 0 {
				v := cd.readOps
				d.ReadOps = &v
			}
			if cd.valid&diskValidWriteOps != 0 {
				v := cd.writeOps
				d.WriteOps = &v
			}
			if cd.valid&diskValidLatency != 0 {
				v := cd.latency
				d.Latency = &v
			}
			if cd.valid&diskValidReadLatency != 0 {
				v := cd.readLatency
				d.ReadLatency = &v
			}
			if cd.valid&diskValidWriteLatency != 0 {
				v := cd.writeLatency
				d.WriteLatency = &v
			}
			return d
		}
		for i := 0; i < int(cp.diskCount); i++ {
			p.Disks = append(p.Disks, unpackDisk(cp.diskInline[i]))
		}
		for _, cd := range cp.diskExtra {
			p.Disks = append(p.Disks, unpackDisk(cd))
		}
	} else {
		p.Disks = []DiskIO{}
	}
	return p
}

// 调用时已持有 m.mu。保留原始采样，缩小选区时仍能取得细节。
func (m *Module) recordPoint(point Point) {
	m.history.push(point)
}

func (m *Module) HistoryPoints(c *gin.Context) {
	start, startErr := strconv.ParseInt(c.Query("start"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("end"), 10, 64)
	if startErr != nil || endErr != nil || start > end {
		response.FailEvent(c, response.Invalid, "api.the_time_frame_is_invalid")
		return
	}
	points := []Point{}
	m.mu.RLock()
	start = max(start, m.point.TS.Add(-historySpan).UnixMilli())
	end = min(end, m.point.TS.UnixMilli())
	// 大区间抽样返回，避免用户拖动选区时传输整段原始数据。
	if start <= end {
		step := max(int64(1), (end-start)/360)
		next := start
		for i := 0; i < m.history.count; i++ {
			cp := m.history.slots[(m.history.head+i)%historyCapacity]
			ts := cp.ts.UnixMilli()
			if ts > end {
				break
			}
			if ts >= next {
				points = append(points, m.history.unpack(cp))
				next = ts + step
			}
		}
	}
	m.mu.RUnlock()
	response.OK(c, points)
}
