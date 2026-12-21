package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

func decodeDashboardUsage(row dashboardUsageLog) (dashboardUsageOther, error) {
	var other dashboardUsageOther
	if row.Quota < 0 || row.PromptTokens < 0 || row.CompletionTokens < 0 {
		return other, errors.New("统计日志含无效的金额或用量")
	}
	if row.Other != "" {
		if err := common.UnmarshalJsonStr(row.Other, &other); err != nil {
			return other, errors.New("统计日志用量明细无法解析")
		}
	}
	return other, nil
}

// Workers decode immutable strings from Rows.Scan. Only the SQL reader touches
// hour hashes, counters or buckets. It consumes batches in their input order.
type dashboardDecodeItem struct {
	row    dashboardUsageLog
	target *dashboardHourScan
	digest [sha256.Size]byte
	other  dashboardUsageOther
	err    error
}

func (item *dashboardDecodeItem) decode() {
	item.other, item.err = decodeDashboardUsage(item.row)
	if item.target.hash != nil {
		item.digest = sha256.Sum256([]byte(item.row.Other))
	}
}

const dashboardBatchBytes = 256 << 10

type dashboardDecodeBatch struct {
	ready       sync.WaitGroup
	items       [64]dashboardDecodeItem
	size, bytes int
}

func (b *dashboardDecodeBatch) decode(ctx context.Context) {
	for i := range b.size {
		item := &b.items[i]
		if ctx.Err() != nil {
			return
		}
		item.decode()
		if item.err != nil {
			return
		}
	}
}

type dashboardDecoder struct {
	batches []dashboardDecodeBatch
	next    int
	buckets int
}

func newDashboardDecoder() *dashboardDecoder {
	// Keep at most four batches in flight. On a single CPU the reader
	// decodes each row directly.
	return &dashboardDecoder{batches: make([]dashboardDecodeBatch, min(4, runtime.GOMAXPROCS(0)))}
}

func (d *dashboardDecoder) wait() {
	for i := range d.batches {
		d.batches[i].ready.Wait()
	}
}

func (d *dashboardDecoder) add(item *dashboardDecodeItem) error {
	if item.err != nil {
		return fmt.Errorf("统计失败：%w", item.err)
	}
	if item.target.hash != nil {
		hashDashboardRow(item.target.hash, item.row, item.digest[:])
	}
	target := item.target.fresh
	before := len(target.buckets)
	if err := target.addDecoded(item.row, item.other); err != nil {
		return fmt.Errorf("统计失败：%w", err)
	}
	d.buckets += len(target.buckets) - before
	if d.buckets > dashboardUsageBucketLimit {
		return errors.New("统计分组过多，请缩短时间范围或指定用户")
	}
	return nil
}

func (d *dashboardDecoder) nextBatch(ctx context.Context) error {
	d.next = (d.next + 1) % len(d.batches)
	b := &d.batches[d.next]
	b.ready.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := range b.size {
		item := &b.items[i]
		if err := d.add(item); err != nil {
			return err
		}
	}
	clear(b.items[:b.size])
	b.size, b.bytes = 0, 0
	return nil
}

func (d *dashboardDecoder) flush(ctx context.Context) error {
	d.batches[d.next].decode(ctx)
	for range d.batches {
		if err := d.nextBatch(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (d *dashboardDecoder) push(ctx context.Context, target *dashboardHourScan, row dashboardUsageLog) error {
	size := len(row.Other) + len(row.ModelName) + len(row.TokenName)
	if len(d.batches) == 1 || size > dashboardBatchBytes {
		// Process unusually large logs individually rather than retaining them.
		if len(d.batches) > 1 {
			if err := d.flush(ctx); err != nil {
				return err
			}
		}
		item := dashboardDecodeItem{row: row, target: target}
		item.decode()
		return d.add(&item)
	}
	b := &d.batches[d.next]
	if b.size == len(b.items) || b.bytes+size > dashboardBatchBytes {
		full := b
		full.ready.Go(func() { full.decode(ctx) })
		if err := d.nextBatch(ctx); err != nil {
			return err
		}
		b = &d.batches[d.next]
	}
	b.items[b.size] = dashboardDecodeItem{row: row, target: target}
	b.size++
	b.bytes += size
	return nil
}
