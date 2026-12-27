-- Armarito initial database schema

-- ============================================================================
-- AUTH, SETTINGS & IDEMPOTENCY
-- ============================================================================
CREATE TABLE users (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    username        TEXT NOT NULL UNIQUE COLLATE NOCASE,
    display_name    TEXT NOT NULL DEFAULT '',
    password_hash   TEXT NOT NULL, -- Salted Argon2id password hash
    role            TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('admin', 'member', 'readonly')),
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE sessions (
    token_hash      BLOB PRIMARY KEY, -- SHA-256 of 32-byte random cookie token
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at      TEXT NOT NULL,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_sessions_user ON sessions(user_id);

CREATE TABLE api_keys (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    key_prefix      TEXT NOT NULL, -- First 10 chars for UI identification
    key_hash        BLOB NOT NULL UNIQUE, -- SHA-256 of secret key
    scopes          TEXT NOT NULL DEFAULT 'api,mcp', -- comma-separated: api, mcp, ical, readonly
    last_used_at    TEXT,
    expires_at      TEXT,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_api_keys_user ON api_keys(user_id);

CREATE TABLE settings (
    key             TEXT PRIMARY KEY,
    value           TEXT NOT NULL,
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE idempotency_keys (
    key             TEXT PRIMARY KEY,
    method          TEXT NOT NULL,
    path            TEXT NOT NULL,
    request_hash    BLOB NOT NULL,
    status_code     INTEGER NOT NULL,
    content_type    TEXT NOT NULL DEFAULT 'application/json; charset=utf-8',
    response_body   BLOB NOT NULL,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_idempotency_created ON idempotency_keys(created_at);

-- ============================================================================
-- MASTER CATALOG
-- ============================================================================
CREATE TABLE locations (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE COLLATE NOCASE,
    description     TEXT NOT NULL DEFAULT '',
    is_freezer      INTEGER NOT NULL DEFAULT 0 CHECK (is_freezer IN (0, 1)),
    active          INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE product_groups (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE COLLATE NOCASE,
    description     TEXT NOT NULL DEFAULT '',
    sort_order      INTEGER NOT NULL DEFAULT 0,
    active          INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE shopping_locations (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE COLLATE NOCASE,
    description     TEXT NOT NULL DEFAULT '',
    active          INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE quantity_units (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE COLLATE NOCASE,
    name_plural     TEXT NOT NULL DEFAULT '',
    description     TEXT NOT NULL DEFAULT '',
    active          INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE products (
    id                                       INTEGER PRIMARY KEY AUTOINCREMENT,
    name                                     TEXT NOT NULL UNIQUE COLLATE NOCASE,
    description                              TEXT NOT NULL DEFAULT '',
    active                                   INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    parent_product_id                        INTEGER REFERENCES products(id) ON DELETE SET NULL,
    product_group_id                         INTEGER REFERENCES product_groups(id) ON DELETE SET NULL,
    location_id                              INTEGER NOT NULL REFERENCES locations(id),
    default_consume_location_id              INTEGER REFERENCES locations(id) ON DELETE SET NULL,
    move_on_open                             INTEGER NOT NULL DEFAULT 0 CHECK (move_on_open IN (0, 1)),
    shopping_location_id                     INTEGER REFERENCES shopping_locations(id) ON DELETE SET NULL,
    qu_id_stock                              INTEGER NOT NULL REFERENCES quantity_units(id),
    qu_id_purchase                           INTEGER NOT NULL REFERENCES quantity_units(id),
    qu_id_consume                            INTEGER NOT NULL REFERENCES quantity_units(id),
    qu_id_price                              INTEGER NOT NULL REFERENCES quantity_units(id),
    min_stock_amount                         REAL NOT NULL DEFAULT 0 CHECK (min_stock_amount >= 0),
    cumulate_min_stock_of_children           INTEGER NOT NULL DEFAULT 0 CHECK (cumulate_min_stock_of_children IN (0, 1)),
    due_type                                 TEXT NOT NULL DEFAULT 'best_before' CHECK (due_type IN ('best_before', 'expiration')),
    default_best_before_days                 INTEGER NOT NULL DEFAULT 0, -- -1 = never expires
    default_best_before_days_after_open      INTEGER NOT NULL DEFAULT 0, -- 0 = unchanged
    default_best_before_days_after_freezing  INTEGER NOT NULL DEFAULT 0, -- -1 = never expires
    default_best_before_days_after_thawing   INTEGER NOT NULL DEFAULT 0,
    should_not_be_frozen                     INTEGER NOT NULL DEFAULT 0 CHECK (should_not_be_frozen IN (0, 1)),
    treat_opened_as_out_of_stock             INTEGER NOT NULL DEFAULT 1 CHECK (treat_opened_as_out_of_stock IN (0, 1)),
    disable_open                             INTEGER NOT NULL DEFAULT 0 CHECK (disable_open IN (0, 1)),
    no_own_stock                             INTEGER NOT NULL DEFAULT 0 CHECK (no_own_stock IN (0, 1)),
    hide_on_stock_overview                   INTEGER NOT NULL DEFAULT 0 CHECK (hide_on_stock_overview IN (0, 1)),
    not_check_stock_fulfillment_for_recipes  INTEGER NOT NULL DEFAULT 0 CHECK (not_check_stock_fulfillment_for_recipes IN (0, 1)),
    enable_tare_weight                       INTEGER NOT NULL DEFAULT 0 CHECK (enable_tare_weight IN (0, 1)),
    tare_weight                              REAL NOT NULL DEFAULT 0 CHECK (tare_weight >= 0),
    calories                                 REAL NOT NULL DEFAULT 0 CHECK (calories >= 0), -- per 1 stock QU
    quick_consume_amount                     REAL NOT NULL DEFAULT 1 CHECK (quick_consume_amount > 0),
    quick_open_amount                        REAL NOT NULL DEFAULT 1 CHECK (quick_open_amount > 0),
    picture_file_name                        TEXT,
    created_at                               TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at                               TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX idx_products_parent ON products(parent_product_id) WHERE parent_product_id IS NOT NULL;
CREATE INDEX idx_products_group  ON products(product_group_id) WHERE product_group_id IS NOT NULL;

CREATE TABLE quantity_unit_conversions (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    from_qu_id      INTEGER NOT NULL REFERENCES quantity_units(id) ON DELETE CASCADE,
    to_qu_id        INTEGER NOT NULL REFERENCES quantity_units(id) ON DELETE CASCADE,
    factor          REAL NOT NULL CHECK (factor > 0),
    product_id      INTEGER REFERENCES products(id) ON DELETE CASCADE, -- NULL = global conversion
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
-- SQLite treats NULLs as distinct in plain UNIQUE constraints, so enforce both partial unique indexes:
CREATE UNIQUE INDEX idx_quc_global  ON quantity_unit_conversions(from_qu_id, to_qu_id) WHERE product_id IS NULL;
CREATE UNIQUE INDEX idx_quc_product ON quantity_unit_conversions(from_qu_id, to_qu_id, product_id) WHERE product_id IS NOT NULL;

CREATE TABLE product_barcodes (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    product_id           INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    barcode              TEXT NOT NULL UNIQUE,
    qu_id                INTEGER REFERENCES quantity_units(id) ON DELETE SET NULL,
    amount               REAL CHECK (amount IS NULL OR amount > 0),
    shopping_location_id INTEGER REFERENCES shopping_locations(id) ON DELETE SET NULL,
    last_price_micros    INTEGER,
    note                 TEXT NOT NULL DEFAULT '',
    created_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_barcodes_product ON product_barcodes(product_id);

CREATE TABLE external_barcode_cache (
    barcode         TEXT PRIMARY KEY,
    provider        TEXT NOT NULL,
    payload_json    TEXT NOT NULL,
    fetched_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- ============================================================================
-- RECIPES (declared before stock_ledger so stock_ledger.recipe_id FK resolves)
-- ============================================================================
CREATE TABLE recipes (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    name                    TEXT NOT NULL UNIQUE COLLATE NOCASE,
    description             TEXT NOT NULL DEFAULT '', -- Markdown preparation steps
    base_servings           REAL NOT NULL DEFAULT 1 CHECK (base_servings > 0),
    desired_servings        REAL NOT NULL DEFAULT 1 CHECK (desired_servings > 0),
    not_check_shopping_list INTEGER NOT NULL DEFAULT 0 CHECK (not_check_shopping_list IN (0, 1)),
    produces_product_id     INTEGER REFERENCES products(id) ON DELETE SET NULL,
    produces_product_qty    REAL NOT NULL DEFAULT 1 CHECK (produces_product_qty > 0),
    picture_file_name       TEXT,
    created_at              TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at              TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE recipe_ingredients (
    id                               INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id                        INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    product_id                       INTEGER NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    amount                           REAL NOT NULL CHECK (amount > 0), -- In qu_id
    qu_id                            INTEGER NOT NULL REFERENCES quantity_units(id),
    ingredient_group                 TEXT NOT NULL DEFAULT '',
    note                             TEXT NOT NULL DEFAULT '',
    variable_amount                  TEXT NOT NULL DEFAULT '', -- e.g. "to taste"
    only_check_single_unit_in_stock  INTEGER NOT NULL DEFAULT 0 CHECK (only_check_single_unit_in_stock IN (0, 1)),
    not_check_stock_fulfillment      INTEGER NOT NULL DEFAULT 0 CHECK (not_check_stock_fulfillment IN (0, 1)),
    price_factor                     REAL NOT NULL DEFAULT 1 CHECK (price_factor >= 0),
    round_up                         INTEGER NOT NULL DEFAULT 0 CHECK (round_up IN (0, 1)),
    sort_order                       INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_recipe_ing_recipe ON recipe_ingredients(recipe_id, sort_order);

CREATE TABLE recipe_nestings (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id           INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    includes_recipe_id  INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    servings            REAL NOT NULL DEFAULT 1 CHECK (servings > 0),
    UNIQUE (recipe_id, includes_recipe_id),
    CHECK (recipe_id != includes_recipe_id)
);

-- ============================================================================
-- STOCK LOTS & IMMUTABLE AUDIT LEDGER
-- ============================================================================
CREATE TABLE stock_lots (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    lot_uid              TEXT NOT NULL, -- Tracks the same batch across moves, opens, and printed labels
    product_id           INTEGER NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    location_id          INTEGER NOT NULL REFERENCES locations(id),
    shopping_location_id INTEGER REFERENCES shopping_locations(id) ON DELETE SET NULL,
    amount               REAL NOT NULL CHECK (amount > 0), -- Always in product.qu_id_stock
    best_before_date     TEXT, -- PlainDate YYYY-MM-DD; NULL = never expires
    purchased_date       TEXT NOT NULL, -- PlainDate YYYY-MM-DD
    price_micros         INTEGER, -- Unit price per 1 stock QU
    opened               INTEGER NOT NULL DEFAULT 0 CHECK (opened IN (0, 1)),
    opened_date          TEXT, -- PlainDate YYYY-MM-DD
    note                 TEXT NOT NULL DEFAULT '',
    created_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_stock_lots_fifo ON stock_lots(product_id, opened DESC, COALESCE(best_before_date, '9999-12-31') ASC, purchased_date ASC, id ASC);
CREATE INDEX idx_stock_lots_loc  ON stock_lots(location_id, product_id);
CREATE INDEX idx_stock_lots_uid  ON stock_lots(lot_uid);

CREATE TABLE stock_ledger (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    transaction_id       TEXT NOT NULL, -- Groups atomic multi-step actions (e.g. cook_recipe)
    correlation_id       TEXT, -- Pairs linked rows (transfer_from/to, edit_old/new)
    lot_uid              TEXT NOT NULL,
    product_id           INTEGER NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    location_id          INTEGER REFERENCES locations(id) ON DELETE SET NULL,
    shopping_location_id INTEGER REFERENCES shopping_locations(id) ON DELETE SET NULL,
    recipe_id            INTEGER REFERENCES recipes(id) ON DELETE SET NULL,
    user_id              INTEGER REFERENCES users(id) ON DELETE SET NULL,
    transaction_type     TEXT NOT NULL CHECK (transaction_type IN (
                            'purchase', 'consume', 'open', 'transfer_from', 'transfer_to',
                            'inventory_correction', 'self_production', 'edit_old', 'edit_new'
                         )),
    amount               REAL NOT NULL, -- Positive for additions, negative for removals (stock QU)
    best_before_date     TEXT,
    purchased_date       TEXT,
    used_date            TEXT,
    opened_date          TEXT,
    price_micros         INTEGER,
    spoiled              INTEGER NOT NULL DEFAULT 0 CHECK (spoiled IN (0, 1)),
    note                 TEXT NOT NULL DEFAULT '',
    undone               INTEGER NOT NULL DEFAULT 0 CHECK (undone IN (0, 1)),
    undone_at            TEXT,
    created_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_ledger_tx      ON stock_ledger(transaction_id) WHERE undone = 0;
CREATE INDEX idx_ledger_lot     ON stock_ledger(lot_uid, id) WHERE undone = 0;
CREATE INDEX idx_ledger_product ON stock_ledger(product_id, created_at DESC);

-- ============================================================================
-- SHOPPING LISTS
-- ============================================================================
CREATE TABLE shopping_lists (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE COLLATE NOCASE,
    description     TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE shopping_list_items (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    shopping_list_id INTEGER NOT NULL REFERENCES shopping_lists(id) ON DELETE CASCADE,
    product_id       INTEGER REFERENCES products(id) ON DELETE CASCADE,
    amount           REAL NOT NULL DEFAULT 1 CHECK (amount > 0), -- In qu_id (or stock QU if qu_id NULL)
    qu_id            INTEGER REFERENCES quantity_units(id) ON DELETE SET NULL,
    note             TEXT NOT NULL DEFAULT '',
    done             INTEGER NOT NULL DEFAULT 0 CHECK (done IN (0, 1)),
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_sli_list ON shopping_list_items(shopping_list_id, done);

-- ============================================================================
-- MEAL PLAN
-- ============================================================================
CREATE TABLE meal_plan_sections (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL UNIQUE COLLATE NOCASE,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    time_info   TEXT NOT NULL DEFAULT '' -- Optional HH:MM wall-clock hint
);

CREATE TABLE meal_plan_entries (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    day              TEXT NOT NULL, -- PlainDate YYYY-MM-DD
    section_id       INTEGER REFERENCES meal_plan_sections(id) ON DELETE SET NULL,
    entry_type       TEXT NOT NULL CHECK (entry_type IN ('recipe', 'product', 'note')),
    recipe_id        INTEGER REFERENCES recipes(id) ON DELETE CASCADE,
    recipe_servings  REAL CHECK (recipe_servings IS NULL OR recipe_servings > 0),
    product_id       INTEGER REFERENCES products(id) ON DELETE CASCADE,
    product_amount   REAL CHECK (product_amount IS NULL OR product_amount > 0),
    product_qu_id    INTEGER REFERENCES quantity_units(id) ON DELETE SET NULL,
    note             TEXT NOT NULL DEFAULT '',
    done             INTEGER NOT NULL DEFAULT 0 CHECK (done IN (0, 1)),
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_meal_plan_day ON meal_plan_entries(day, section_id);

-- ============================================================================
-- FULL-TEXT SEARCH INDEXES
-- ============================================================================
CREATE VIRTUAL TABLE products_fts USING fts5(
    name, description, content='products', content_rowid='id', tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER products_fts_ai AFTER INSERT ON products BEGIN
    INSERT INTO products_fts(rowid, name, description) VALUES (new.id, new.name, new.description);
END;
CREATE TRIGGER products_fts_ad AFTER DELETE ON products BEGIN
    INSERT INTO products_fts(products_fts, rowid, name, description) VALUES('delete', old.id, old.name, old.description);
END;
CREATE TRIGGER products_fts_au AFTER UPDATE ON products BEGIN
    INSERT INTO products_fts(products_fts, rowid, name, description) VALUES('delete', old.id, old.name, old.description);
    INSERT INTO products_fts(rowid, name, description) VALUES (new.id, new.name, new.description);
END;

CREATE VIRTUAL TABLE recipes_fts USING fts5(
    name, description, content='recipes', content_rowid='id', tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER recipes_fts_ai AFTER INSERT ON recipes BEGIN
    INSERT INTO recipes_fts(rowid, name, description) VALUES (new.id, new.name, new.description);
END;
CREATE TRIGGER recipes_fts_ad AFTER DELETE ON recipes BEGIN
    INSERT INTO recipes_fts(recipes_fts, rowid, name, description) VALUES('delete', old.id, old.name, old.description);
END;
CREATE TRIGGER recipes_fts_au AFTER UPDATE ON recipes BEGIN
    INSERT INTO recipes_fts(recipes_fts, rowid, name, description) VALUES('delete', old.id, old.name, old.description);
    INSERT INTO recipes_fts(rowid, name, description) VALUES (new.id, new.name, new.description);
END;

-- Default initial shopping list & meal plan sections so fresh installs work immediately
INSERT INTO shopping_lists (id, name, description) VALUES (1, 'Main Shopping List', 'Default household shopping list');
INSERT INTO meal_plan_sections (name, sort_order, time_info) VALUES
    ('Breakfast', 10, '08:00'),
    ('Lunch',     20, '13:00'),
    ('Dinner',    30, '19:00'),
    ('Snacks',    40, '');
