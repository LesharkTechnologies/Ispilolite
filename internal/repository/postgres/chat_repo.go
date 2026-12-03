package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ispilolite/internal/models"
	"ispilolite/pkg/database"
)

type ChatRepository struct {
	reader *sql.DB
	writer *sql.DB
}

func NewChatRepository() (*ChatRepository, error) {
	reader, err := database.MustReader()
	if err != nil {
		return nil, err
	}
	writer, err := database.MustWriter()
	if err != nil {
		return nil, err
	}
	return &ChatRepository{reader: reader, writer: writer}, nil
}

func (r *ChatRepository) Create(ctx context.Context, message *models.ChatMessage) error {
	attachments, err := json.Marshal(message.AttachmentURLs)
	if err != nil {
		return err
	}
	result, err := r.writer.ExecContext(ctx, `INSERT INTO job_messages(id,request_id,sender_id,body,attachment_urls,created_at)
		SELECT $1,j.id,$3,$4,$5,$6 FROM service_requests j WHERE j.id=$2 AND j.deleted_at IS NULL AND
		(j.customer_id=$3 OR j.target_isp_id=$3 OR j.target_technician_id=$3 OR j.assigned_isp_id=$3 OR j.assigned_technician_id=$3
		 OR EXISTS(SELECT 1 FROM service_request_applications a WHERE a.request_id=j.id AND a.applicant_id=$3)
		 OR EXISTS(SELECT 1 FROM matches x WHERE x.request_id=j.id AND x.provider_id=$3 AND x.status IN ('notified','seen','accepted','assigned'))
		 OR EXISTS(SELECT 1 FROM technicians t WHERE t.user_id=$3 AND t.id IN (j.target_technician_id,j.assigned_technician_id)))
		 ON CONFLICT(id) DO NOTHING`,
		message.ID, message.JobRequestID, message.SenderID, message.Body, attachments, message.CreatedAt)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists bool
		if checkErr := r.reader.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM job_messages WHERE id=$1 AND sender_id=$2)`, message.ID, message.SenderID).Scan(&exists); checkErr == nil && exists {
			return models.ErrChatMessageExists
		}
		return sql.ErrNoRows
	}
	return nil
}

func (r *ChatRepository) List(ctx context.Context, jobID, userID string, before time.Time, limit int) ([]*models.ChatMessage, error) {
	if before.IsZero() {
		before = time.Now().UTC().Add(time.Minute)
	}
	rows, err := r.reader.QueryContext(ctx, `SELECT m.id,m.request_id,m.sender_id,u.name,u.role,m.body,m.attachment_urls,
		(SELECT read_at FROM job_message_receipts rr WHERE rr.message_id=m.id AND rr.user_id<>m.sender_id ORDER BY read_at DESC LIMIT 1),m.created_at,m.edited_at
		FROM job_messages m JOIN users u ON u.id=m.sender_id JOIN service_requests j ON j.id=m.request_id
		WHERE m.request_id=$1 AND m.deleted_at IS NULL AND m.created_at<$3 AND
		(j.customer_id=$2 OR j.target_isp_id=$2 OR j.target_technician_id=$2 OR j.assigned_isp_id=$2 OR j.assigned_technician_id=$2
		 OR EXISTS(SELECT 1 FROM service_request_applications a WHERE a.request_id=j.id AND a.applicant_id=$2)
		 OR EXISTS(SELECT 1 FROM matches x WHERE x.request_id=j.id AND x.provider_id=$2 AND x.status IN ('notified','seen','accepted','assigned'))
		 OR EXISTS(SELECT 1 FROM technicians t WHERE t.user_id=$2 AND t.id IN (j.target_technician_id,j.assigned_technician_id)))
		ORDER BY m.created_at DESC LIMIT $4`, jobID, userID, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*models.ChatMessage, 0)
	for rows.Next() {
		message := &models.ChatMessage{}
		var attachments []byte
		var readAt, editedAt sql.NullTime
		if err := rows.Scan(&message.ID, &message.JobRequestID, &message.SenderID, &message.SenderName,
			&message.SenderRole, &message.Body, &attachments, &readAt, &message.CreatedAt, &editedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(attachments, &message.AttachmentURLs)
		if readAt.Valid {
			value := readAt.Time
			message.ReadAt = &value
		}
		if editedAt.Valid {
			value := editedAt.Time
			message.EditedAt = &value
		}
		items = append(items, message)
	}
	return items, rows.Err()
}

func (r *ChatRepository) MarkRead(ctx context.Context, jobID, userID string) error {
	result, err := r.writer.ExecContext(ctx, `INSERT INTO job_message_receipts(message_id,user_id,read_at)
		SELECT m.id,$2,now() FROM job_messages m JOIN service_requests j ON j.id=m.request_id
		WHERE m.request_id=$1 AND m.sender_id<>$2 AND m.deleted_at IS NULL AND
		(j.customer_id=$2 OR j.target_isp_id=$2 OR j.target_technician_id=$2 OR j.assigned_isp_id=$2 OR j.assigned_technician_id=$2
		 OR EXISTS(SELECT 1 FROM service_request_applications a WHERE a.request_id=j.id AND a.applicant_id=$2)
		 OR EXISTS(SELECT 1 FROM matches x WHERE x.request_id=j.id AND x.provider_id=$2 AND x.status IN ('notified','seen','accepted','assigned')))
		ON CONFLICT(message_id,user_id) DO UPDATE SET read_at=EXCLUDED.read_at`, jobID, userID)
	if err != nil {
		return err
	}
	_, err = result.RowsAffected()
	return err
}

func (r *ChatRepository) Participants(ctx context.Context, jobID, userID string) ([]string, error) {
	var customer, targetISP, targetTech, assignedISP, assignedTech sql.NullString
	err := r.reader.QueryRowContext(ctx, `SELECT customer_id::text,target_isp_id::text,
		COALESCE((SELECT user_id::text FROM technicians WHERE id=target_technician_id),target_technician_id::text),
		assigned_isp_id::text,COALESCE((SELECT user_id::text FROM technicians WHERE id=assigned_technician_id),assigned_technician_id::text)
		FROM service_requests WHERE id=$1 AND deleted_at IS NULL AND
		(customer_id=$2 OR target_isp_id=$2 OR target_technician_id=$2 OR assigned_isp_id=$2 OR assigned_technician_id=$2
		 OR EXISTS(SELECT 1 FROM service_request_applications a WHERE a.request_id=service_requests.id AND a.applicant_id=$2)
		 OR EXISTS(SELECT 1 FROM matches x WHERE x.request_id=service_requests.id AND x.provider_id=$2 AND x.status IN ('notified','seen','accepted','assigned'))
		 OR EXISTS(SELECT 1 FROM technicians t WHERE t.user_id=$2 AND t.id IN (target_technician_id,assigned_technician_id)))`, jobID, userID).
		Scan(&customer, &targetISP, &targetTech, &assignedISP, &assignedTech)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sql.ErrNoRows
	}
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]string, 0, 5)
	for _, value := range []sql.NullString{customer, targetISP, targetTech, assignedISP, assignedTech} {
		if value.Valid && value.String != "" && !seen[value.String] {
			seen[value.String] = true
			out = append(out, value.String)
		}
	}
	return out, nil
}

func (r *ChatRepository) SetPresence(ctx context.Context, userID string, seen time.Time) error {
	_, err := r.writer.ExecContext(ctx, `INSERT INTO user_chat_presence(user_id,last_seen_at,updated_at) VALUES($1,$2,$2)
		ON CONFLICT(user_id) DO UPDATE SET last_seen_at=EXCLUDED.last_seen_at,updated_at=EXCLUDED.updated_at`, userID, seen)
	return err
}

func (r *ChatRepository) Conversations(ctx context.Context, userID, query string, limit int) ([]*models.ChatConversation, error) {
	rows, err := r.reader.QueryContext(ctx, `
		WITH accessible AS (
		 SELECT DISTINCT j.id,j.service_type,j.customer_id,j.target_isp_id,j.target_technician_id,j.assigned_isp_id,j.assigned_technician_id
		 FROM service_requests j
		 LEFT JOIN service_request_applications a ON a.request_id=j.id AND a.applicant_id=$1
		 LEFT JOIN matches x ON x.request_id=j.id AND x.provider_id=$1
		 WHERE j.deleted_at IS NULL AND (j.customer_id=$1 OR j.target_isp_id=$1 OR j.target_technician_id=$1 OR
		  j.assigned_isp_id=$1 OR j.assigned_technician_id=$1 OR a.id IS NOT NULL OR x.id IS NOT NULL)
		), latest AS (
		 SELECT DISTINCT ON (m.request_id) m.request_id,m.body,m.attachment_urls,m.created_at
		 FROM job_messages m JOIN accessible a ON a.id=m.request_id WHERE m.deleted_at IS NULL
		 ORDER BY m.request_id,m.created_at DESC
		)
		SELECT a.id::text,COALESCE(NULLIF(a.service_type,''),'Job conversation'),
		 COALESCE(peer.name,'Job participant'),COALESCE(peer.avatar_url,''),
		 COALESCE(NULLIF(l.body,''),CASE WHEN jsonb_array_length(COALESCE(l.attachment_urls,'[]'::jsonb))>0 THEN 'Media attachment' ELSE '' END),
		 l.created_at,
		 (SELECT count(*) FROM job_messages m WHERE m.request_id=a.id AND m.sender_id<>$1 AND m.deleted_at IS NULL
		   AND NOT EXISTS(SELECT 1 FROM job_message_receipts rr WHERE rr.message_id=m.id AND rr.user_id=$1)),
		 p.last_seen_at
		FROM accessible a
		LEFT JOIN latest l ON l.request_id=a.id
		LEFT JOIN LATERAL (SELECT u.id,u.name,u.avatar_url FROM users u WHERE u.id<>$1 AND (
		 u.id IN (a.customer_id,a.target_isp_id,a.target_technician_id,a.assigned_isp_id,a.assigned_technician_id)
		 OR EXISTS(SELECT 1 FROM service_request_applications app WHERE app.request_id=a.id AND app.applicant_id=u.id)
		 OR EXISTS(SELECT 1 FROM technicians t WHERE t.user_id=u.id AND t.id IN (a.target_technician_id,a.assigned_technician_id))
		 ) ORDER BY CASE WHEN u.id=a.customer_id THEN 0 ELSE 1 END LIMIT 1) peer ON true
		LEFT JOIN user_chat_presence p ON p.user_id=peer.id
		WHERE l.request_id IS NOT NULL AND ($2='' OR a.service_type ILIKE '%'||$2||'%' OR peer.name ILIKE '%'||$2||'%')
		ORDER BY l.created_at DESC LIMIT $3`, userID, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*models.ChatConversation, 0)
	for rows.Next() {
		item := &models.ChatConversation{}
		var lastAt, seenAt sql.NullTime
		if err := rows.Scan(&item.JobRequestID, &item.Title, &item.PeerName, &item.PeerAvatar, &item.LastMessage, &lastAt, &item.UnreadCount, &seenAt); err != nil {
			return nil, err
		}
		if lastAt.Valid {
			value := lastAt.Time
			item.LastMessageAt = &value
		}
		if seenAt.Valid {
			value := seenAt.Time
			item.LastSeenAt = &value
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *ChatRepository) Delete(ctx context.Context, messageID, userID string, isAdmin bool) (string, error) {
	var jobID string
	var err error
	if isAdmin {
		err = r.writer.QueryRowContext(ctx, `UPDATE job_messages SET deleted_at=now() WHERE id=$1 AND deleted_at IS NULL RETURNING request_id::text`, messageID).Scan(&jobID)
	} else {
		err = r.writer.QueryRowContext(ctx, `UPDATE job_messages SET deleted_at=now() WHERE id=$1 AND sender_id=$2 AND deleted_at IS NULL RETURNING request_id::text`, messageID, userID).Scan(&jobID)
	}
	if err != nil {
		return "", err
	}
	return jobID, nil
}
