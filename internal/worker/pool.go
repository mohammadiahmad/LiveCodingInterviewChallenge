package worker

import (
	"context"
	"log"
	"sync"

	"LiveCodingInterviewChallenge/internal/task"
)

type Processor func(context.Context, task.Task) error
type Pool struct {
	repo      *task.Repository
	queue     chan string
	processor Processor
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	once      sync.Once
	submitMu  sync.RWMutex
	closed    bool
}

func NewPool(parent context.Context, repo *task.Repository, workers, capacity int, processor Processor) *Pool {
	ctx, cancel := context.WithCancel(parent)
	p := &Pool{repo: repo, queue: make(chan string, capacity), processor: processor, ctx: ctx, cancel: cancel}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.run()
	}
	return p
}

func (p *Pool) TrySubmit(id string) bool {
	p.submitMu.RLock()
	defer p.submitMu.RUnlock()
	if p.closed {
		return false
	}
	select {
	case <-p.ctx.Done():
		return false
	default:
	}
	select {
	case p.queue <- id:
		return true
	default:
		return false
	}
}

func (p *Pool) run() {
	defer p.wg.Done()
	for {
		select {
		case <-p.ctx.Done():
			return
		case id, ok := <-p.queue:
			if !ok {
				return
			}
			p.process(id)
		}
	}
}

func (p *Pool) process(id string) {
	ctx := p.ctx
	t, err := p.repo.Get(ctx, id)
	if err == nil {
		err = p.repo.UpdateProcessingStatus(ctx, id, task.StatusProcessing)
		t.ProcessingStatus = task.StatusProcessing
	}
	if err == nil && p.processor != nil {
		err = p.processor(ctx, t)
	}
	status := task.StatusCompleted
	if err != nil {
		status = task.StatusFailed
		log.Printf("process task %s: %v", id, err)
	}
	if err := p.repo.UpdateProcessingStatus(context.Background(), id, status); err != nil {
		log.Printf("save task status %s: %v", id, err)
	}
}

// Shutdown stops submissions, drains accepted work, and then stops workers.
func (p *Pool) Shutdown() {
	p.once.Do(func() {
		p.submitMu.Lock()
		p.closed = true
		close(p.queue)
		p.submitMu.Unlock()
		p.wg.Wait()
		p.cancel()
	})
}
