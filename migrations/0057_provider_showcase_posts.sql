BEGIN;

-- Provider Showcase Posts for ISPs and Technicians
CREATE TABLE IF NOT EXISTS provider_posts (
  id UUID PRIMARY KEY,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  author_role TEXT NOT NULL DEFAULT 'isp' CHECK(author_role IN ('isp', 'technician')),
  title TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  media_urls JSONB NOT NULL DEFAULT '[]',
  status TEXT NOT NULL DEFAULT 'published' CHECK(status IN ('draft', 'published', 'archived')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS provider_posts_user_idx ON provider_posts(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS provider_posts_status_idx ON provider_posts(status, created_at DESC);

-- Post Likes
CREATE TABLE IF NOT EXISTS post_likes (
  post_id UUID NOT NULL REFERENCES provider_posts(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (post_id, user_id)
);

CREATE INDEX IF NOT EXISTS post_likes_post_idx ON post_likes(post_id);

-- Post Comments
CREATE TABLE IF NOT EXISTS post_comments (
  id UUID PRIMARY KEY,
  post_id UUID NOT NULL REFERENCES provider_posts(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  author_name TEXT NOT NULL DEFAULT '',
  author_avatar TEXT NOT NULL DEFAULT '',
  content TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS post_comments_post_idx ON post_comments(post_id, created_at ASC);

-- Migrate any existing technician_posts into provider_posts
INSERT INTO provider_posts (id, user_id, author_role, title, description, media_urls, status, created_at, updated_at)
SELECT id, technician_id, 'technician', title, description, media_urls, status, created_at, updated_at
FROM technician_posts
ON CONFLICT (id) DO NOTHING;

COMMIT;
