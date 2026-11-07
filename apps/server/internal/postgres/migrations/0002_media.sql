-- Media objects are content addressed by the SHA-256 of the card variant.
-- staged: uploaded, not yet attached. active: a menu item uses it.
-- orphan: detached, kept for the retention period before garbage collection.
CREATE TABLE media_objects (
    id text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{64}$'),
    mime text NOT NULL,
    bytes integer NOT NULL CHECK (bytes > 0),
    width integer NOT NULL CHECK (width > 0),
    height integer NOT NULL CHECK (height > 0),
    status text NOT NULL DEFAULT 'staged' CHECK (status IN ('staged','active','orphan')),
    created_at timestamptz NOT NULL DEFAULT now(),
    orphaned_at timestamptz,
    CHECK ((status = 'orphan') = (orphaned_at IS NOT NULL))
);
ALTER TABLE menu_items ADD COLUMN media_id text REFERENCES media_objects(id);
ALTER TABLE menu_items DROP COLUMN image_url;
CREATE INDEX menu_items_media_idx ON menu_items (media_id) WHERE media_id IS NOT NULL;
