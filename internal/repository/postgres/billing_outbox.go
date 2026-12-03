package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"time"

	"ispilolite/internal/models"
	"ispilolite/pkg/notifications"
	"ispilolite/pkg/queue"
)

func StartBillingOutboxWorker(ctx context.Context, db *sql.DB, logger *log.Logger) {
	if db == nil {
		return
	}
	if logger == nil {
		logger = log.Default()
	}
	run := func() {
		// A silent owner timeout escalates to review and never transfers ownership.
		_, _ = db.ExecContext(ctx, `UPDATE billing_ownership_claims SET status='under_admin_review',version=version+1,updated_at=now() WHERE status='pending_owner_response' AND owner_response_due_at<=now()`)
		// Expiry changes only protection; verified ownership remains untouched.
		// The reminder uniqueness key also makes the expiry notification safe when
		// multiple workers happen to run during deployment overlap.
		_, _ = db.ExecContext(ctx, `WITH expired AS (
			UPDATE billing_protections p SET status='expired',updated_at=now()
			FROM billing_systems b WHERE b.id=p.billing_system_id AND p.status='active' AND p.expires_at<=now()
			RETURNING p.id,p.billing_system_id,b.owner_id
		), marked AS (
			INSERT INTO billing_protection_reminders(protection_id,reminder_code)
			SELECT id,'expired' FROM expired ON CONFLICT DO NOTHING RETURNING protection_id
		) INSERT INTO billing_notification_outbox(id,user_id,event_type,title,message,data)
		SELECT gen_random_uuid(),e.owner_id,'billing.protection.expired','Protection expired','Your anti-impersonation protection has expired. Verified ownership remains unchanged.',jsonb_build_object('billing_system_id',e.billing_system_id)
		FROM expired e JOIN marked m ON m.protection_id=e.id WHERE e.owner_id IS NOT NULL`)
		for _, r := range []struct{ code, window string }{{"30d", "30 days"}, {"7d", "7 days"}, {"1d", "1 day"}} {
			{
				_, _ = db.ExecContext(ctx, `WITH due AS (SELECT p.id,b.owner_id,p.billing_system_id,p.expires_at FROM billing_protections p JOIN billing_systems b ON b.id=p.billing_system_id WHERE p.status='active' AND b.owner_id IS NOT NULL AND p.expires_at>now() AND p.expires_at<=now()+$1::interval AND ($3<>'30d' OR p.term_code IN ('3mo','6mo','1yr'))),marked AS (INSERT INTO billing_protection_reminders(protection_id,reminder_code) SELECT id,$2 FROM due ON CONFLICT DO NOTHING RETURNING protection_id) INSERT INTO billing_notification_outbox(id,user_id,event_type,title,message,data) SELECT gen_random_uuid(),d.owner_id,'billing.protection.expiring','Protection expiring','Your anti-impersonation protection expires soon. Verified ownership is unaffected.',jsonb_build_object('billing_system_id',d.billing_system_id,'expires_at',d.expires_at) FROM due d JOIN marked m ON m.protection_id=d.id`, r.window, r.code, r.code)
			}
		}
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return
		}
		defer tx.Rollback()
		rows, e := tx.QueryContext(ctx, `SELECT id,user_id,COALESCE(channel,'in_app'),event_type,title,message,data FROM billing_notification_outbox WHERE status IN ('pending','failed') AND available_at<=now() ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 50`)
		if e != nil {
			return
		}
		type event struct {
			id, user, channel, kind, title, message string
			data                                    []byte
		}
		events := []event{}
		for rows.Next() {
			var i event
			if rows.Scan(&i.id, &i.user, &i.channel, &i.kind, &i.title, &i.message, &i.data) == nil {
				events = append(events, i)
			}
		}
		if e = rows.Err(); e != nil {
			_ = rows.Close()
			return
		}
		_ = rows.Close()
		for _, i := range events {
			if i.channel != "in_app" {
				// External delivery uses the existing notification worker webhook.
				// It receives a channel-specific event with no private evidence.
				payload := map[string]interface{}{}
				_ = json.Unmarshal(i.data, &payload)
				payload["channel"] = i.channel
				payload["template"] = billingDeliveryTemplate(i.kind)
				var phone, email string
				_ = tx.QueryRowContext(ctx, `SELECT COALESCE(phone,''),COALESCE(email,'') FROM users WHERE id=$1`, i.user).Scan(&phone, &email)
				if i.channel == "sms" {
					payload["recipient"] = phone
				} else {
					payload["recipient"] = email
				}
				queue.PublishBestEffort(queue.NotificationExchange, queue.NotificationSMSQueue, queue.Event{Type: "billing." + i.channel, AggregateID: i.id, RecipientID: i.user, Data: map[string]interface{}{"title": i.title, "body": i.message, "notification_type": i.kind, "data": payload}})
				_, e = tx.ExecContext(ctx, `UPDATE billing_notification_outbox SET status='delivered',attempts=attempts+1,delivered_at=now(),last_error='' WHERE id=$1`, i.id)
			} else {
				_, e = tx.ExecContext(ctx, `INSERT INTO notifications(id,user_id,type,title,message,data,created_at) VALUES($1,$2,$3,$4,$5,$6,now()) ON CONFLICT(id) DO NOTHING`, i.id, i.user, i.kind, i.title, i.message, i.data)
				if e != nil {
					_, _ = tx.ExecContext(ctx, `UPDATE billing_notification_outbox SET status='failed',attempts=attempts+1,last_error=$2,available_at=now()+interval '1 minute' WHERE id=$1`, i.id, e.Error())
				} else {
					_, _ = tx.ExecContext(ctx, `UPDATE billing_notification_outbox SET status='delivered',attempts=attempts+1,delivered_at=now(),last_error='' WHERE id=$1`, i.id)
					// Match ordinary in-app notification behaviour: persist first, then
					// notify active SSE clients and best-effort mobile push recipients.
					payload := map[string]interface{}{}
					_ = json.Unmarshal(i.data, &payload)
					notification := &models.Notification{ID: i.id, UserID: i.user, Type: i.kind, Title: i.title, Message: i.message, Data: payload, CreatedAt: time.Now().UTC()}
					notifications.Default.Publish(notification)
					deviceRows, queryErr := tx.QueryContext(ctx, `SELECT token FROM user_device_tokens WHERE user_id=$1 AND enabled=true ORDER BY last_seen_at DESC LIMIT 20`, i.user)
					if queryErr == nil {
						tokens := make([]string, 0)
						for deviceRows.Next() {
							var token string
							if deviceRows.Scan(&token) == nil {
								tokens = append(tokens, token)
							}
						}
						if deviceErr := deviceRows.Err(); deviceErr != nil {
							_ = deviceRows.Close()
							_, _ = tx.ExecContext(ctx, `UPDATE billing_notification_outbox SET status='failed',attempts=attempts+1,last_error=$2,available_at=now()+interval '1 minute' WHERE id=$1`, i.id, deviceErr.Error())
							continue
						}
						_ = deviceRows.Close()
						if len(tokens) > 0 {
							queue.PublishBestEffort(queue.NotificationExchange, queue.NotificationPushQueue, queue.Event{Type: "notification.push", AggregateID: i.id, RecipientID: i.user, Data: map[string]interface{}{"tokens": tokens, "title": i.title, "body": i.message, "notification_type": i.kind, "data": payload}})
						}
					}
				}
			}
		}
		if e = tx.Commit(); e != nil {
			logger.Printf("billing outbox commit failed: %v", e)
		}
	}
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		run()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

func billingDeliveryTemplate(event string) string {
	switch {
	case event == "billing.claim.received":
		return "billing_claim_received"
	case event == "billing.claim.submitted":
		return "billing_claim_submitted"
	case event == "billing.protection.activated":
		return "billing_protection_activated"
	case event == "billing.protection.expired":
		return "billing_protection_expired"
	default:
		return "billing_notice"
	}
}
