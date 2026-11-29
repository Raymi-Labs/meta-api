package service

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTicketAutoCloseDeadlinesAndBacklog(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous; conn.Close() })
	require.NoError(t, db.AutoMigrate(&model.Ticket{}, &model.TicketMessage{}, &model.TicketAttachment{}))

	now := time.Now()
	insert := func(status string, age time.Duration) *model.Ticket {
		at := now.Add(-age).Unix()
		ticket := &model.Ticket{Status: status, StatusUpdatedAt: at, LastMessageAt: at}
		require.NoError(t, db.Create(ticket).Error)
		return ticket
	}
	for i := 0; i <= ticketAutoTransitionBatchSize; i++ {
		insert("waiting_user", 24*time.Hour+time.Second)
	}
	atDeadline := insert("waiting_user", 24*time.Hour)
	open := insert("open", 8*24*time.Hour)
	processing := insert("in_progress", 8*24*time.Hour)
	resolved := insert("resolved", 7*24*time.Hour)
	oldResolved := insert("resolved", 7*24*time.Hour+time.Second)
	runTicketAutoTransitionOnce(now)
	runTicketAutoTransitionOnce(now)
	for _, ticket := range []*model.Ticket{atDeadline, open, processing, resolved, oldResolved} {
		want := ticket.Status
		if ticket.ID == oldResolved.ID {
			want = "closed"
		}
		require.NoError(t, db.First(ticket, ticket.ID).Error)
		require.Equal(t, want, ticket.Status)
	}
	var total int64
	require.NoError(t, db.Model(&model.TicketMessage{}).Where("event = ?", "status_closed").Count(&total).Error)
	require.EqualValues(t, ticketAutoTransitionBatchSize+2, total)
}
