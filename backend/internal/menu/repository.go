package menu

import (
	"context"
	"errors"
	"fmt"
	"hatamoto.dev/core/internal/contentsource"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/refindex"
)

// Repository defines the interface for menu data operations.
type Repository interface {
	// Menu operations
	CreateMenu(ctx context.Context, input *CreateMenuInput) (*Menu, error)
	GetMenuByID(ctx context.Context, id uuid.UUID) (*Menu, error)
	GetMenuBySlug(ctx context.Context, slug string) (*Menu, error)
	GetMenuByLocation(ctx context.Context, location string) (*Menu, error)
	// GetMenusWithItemsByLocations loads the menu at each location with its
	// item tree in at most two statements. Locations without a menu are absent.
	GetMenusWithItemsByLocations(ctx context.Context, locations []string) (map[string]*Menu, error)
	ListMenus(ctx context.Context) ([]*Menu, error)
	UpdateMenu(ctx context.Context, id uuid.UUID, input *UpdateMenuInput) (*Menu, error)
	DeleteMenu(ctx context.Context, id uuid.UUID) error

	// Menu item operations
	CreateMenuItem(ctx context.Context, menuID uuid.UUID, input *CreateMenuItemInput) (*MenuItem, error)
	GetMenuItemByID(ctx context.Context, id uuid.UUID) (*MenuItem, error)
	UpdateMenuItem(ctx context.Context, id uuid.UUID, input *UpdateMenuItemInput) (*MenuItem, error)
	DeleteMenuItem(ctx context.Context, id uuid.UUID) error

	// Nested operations
	GetMenuWithItems(ctx context.Context, menuID uuid.UUID) (*Menu, error)
	ReorderItems(ctx context.Context, menuID uuid.UUID, items []ReorderInput) error

	// ReplaceMenu applies the menu fields (when set) and replaces every item
	// in one transaction: either all of it happens or none of it.
	ReplaceMenu(ctx context.Context, id uuid.UUID, fields *UpdateMenuInput, items []ReplaceItem) error

	// EnsureMenuAtLocation creates the menu with its items unless a menu
	// already holds the location. The check and the insert run under one
	// per-location lock, so concurrent callers create exactly one menu. The
	// bool reports whether a menu was created; otherwise the existing holder
	// is returned untouched.
	EnsureMenuAtLocation(ctx context.Context, in EnsureInput) (*Menu, bool, error)
}

// EnsureInput describes the menu EnsureMenuAtLocation creates.
type EnsureInput struct {
	Name     string
	Slug     string
	Location string
	Items    []ReplaceItem
}

// lockLocation takes a transaction-scoped lock on a location, so "one holder
// per location" checks and moves do not race.
func lockLocation(ctx context.Context, tx pgx.Tx, location string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hatamoto_menu_location:' || $1))`, location)
	if err != nil {
		return fmt.Errorf("failed to lock menu location: %w", err)
	}
	return nil
}

// moveLocation runs when a menu is saved with location loc: if the location
// changes and take is set, the other holders lose it. A save that keeps the
// current location does nothing, so re-saving one of several legacy holders
// never changes which menu the site renders.
func moveLocation(ctx context.Context, tx pgx.Tx, take bool, loc string, id uuid.UUID) error {
	if !take || loc == "" {
		return nil
	}
	var cur *string
	if err := tx.QueryRow(ctx, `SELECT location FROM hatamoto_menus WHERE id = $1`, id).Scan(&cur); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("failed to read menu location: %w", err)
	}
	if cur != nil && *cur == loc {
		return nil
	}
	return takeLocation(ctx, tx, loc, id)
}

// takeLocation clears the location on every other menu holding it. Menus are
// unassigned (NULL), never deleted.
func takeLocation(ctx context.Context, tx pgx.Tx, location string, keep uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE hatamoto_menus SET location = NULL, updated_at = NOW() WHERE location = $1 AND id <> $2`, location, keep); err != nil {
		return fmt.Errorf("failed to release menu location: %w", err)
	}
	return nil
}

// locationArg is the non-empty location of an optional location value.
func locationArg(loc *string) string {
	if loc == nil {
		return ""
	}
	return *loc
}

// PostgresRepository implements Repository using PostgreSQL.
type PostgresRepository struct {
	db *database.DB
}

// NewPostgresRepository creates a new PostgreSQL menu repository.
func NewPostgresRepository(db *database.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

// CreateMenu inserts a new menu. With TakeLocation the location is taken from its previous holder.
func (r *PostgresRepository) CreateMenu(ctx context.Context, input *CreateMenuInput) (*Menu, error) {
	id := uuid.New()
	now := time.Now()
	loc := locationArg(input.Location)

	var m Menu
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if loc != "" {
			if err := lockLocation(ctx, tx, loc); err != nil {
				return err
			}
			if err := moveLocation(ctx, tx, input.TakeLocation, loc, id); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `
			INSERT INTO hatamoto_menus (id, name, slug, location, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id, name, slug, location, created_at, updated_at
		`, id, input.Name, input.Slug, input.Location, now, now,
		).Scan(&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt)
	})
	if err != nil {
		if isPgUniqueViolation(err) {
			return nil, ErrSlugAlreadyExists
		}
		return nil, fmt.Errorf("failed to create menu: %w", err)
	}
	return &m, nil
}

// GetMenuByID retrieves a menu by ID.
func (r *PostgresRepository) GetMenuByID(ctx context.Context, id uuid.UUID) (*Menu, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, name, slug, location, created_at, updated_at
		FROM hatamoto_menus
		WHERE id = $1
	`

	var m Menu
	err = conn.QueryRow(ctx, query, id).Scan(
		&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMenuNotFound
		}
		return nil, fmt.Errorf("failed to get menu: %w", err)
	}

	return &m, nil
}

// GetMenuBySlug retrieves a menu by slug.
func (r *PostgresRepository) GetMenuBySlug(ctx context.Context, slug string) (*Menu, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, name, slug, location, created_at, updated_at
		FROM hatamoto_menus
		WHERE slug = $1
	`

	var m Menu
	err = conn.QueryRow(ctx, query, slug).Scan(
		&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMenuNotFound
		}
		return nil, fmt.Errorf("failed to get menu by slug: %w", err)
	}

	return &m, nil
}

// GetMenuByLocation retrieves a menu by location.
func (r *PostgresRepository) GetMenuByLocation(ctx context.Context, location string) (*Menu, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, name, slug, location, created_at, updated_at
		FROM hatamoto_menus
		WHERE location = $1
		ORDER BY created_at, id
		LIMIT 1
	`

	var m Menu
	err = conn.QueryRow(ctx, contentsource.Shadow(ctx, query), location).Scan(
		&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMenuNotFound
		}
		return nil, fmt.Errorf("failed to get menu by location: %w", err)
	}

	return &m, nil
}

// ListMenus retrieves all menus for the tenant.
func (r *PostgresRepository) ListMenus(ctx context.Context) ([]*Menu, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, name, slug, location, created_at, updated_at
		FROM hatamoto_menus
		ORDER BY name ASC
	`

	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to list menus: %w", err)
	}
	defer rows.Close()

	var menus []*Menu
	for rows.Next() {
		var m Menu
		if err := rows.Scan(
			&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan menu: %w", err)
		}
		menus = append(menus, &m)
	}

	return menus, rows.Err()
}

// UpdateMenu modifies a menu. With TakeLocation a changed location is taken from its previous holder.
func (r *PostgresRepository) UpdateMenu(ctx context.Context, id uuid.UUID, input *UpdateMenuInput) (*Menu, error) {
	loc := locationArg(input.Location)

	var m Menu
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if loc != "" {
			if err := lockLocation(ctx, tx, loc); err != nil {
				return err
			}
			if err := moveLocation(ctx, tx, input.TakeLocation, loc, id); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `
			UPDATE hatamoto_menus
			SET name = COALESCE($2, name),
			    location = COALESCE($3, location),
			    updated_at = NOW()
			WHERE id = $1
			RETURNING id, name, slug, location, created_at, updated_at
		`, id, input.Name, input.Location).Scan(
			&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMenuNotFound
		}
		return nil, fmt.Errorf("failed to update menu: %w", err)
	}
	return &m, nil
}

// DeleteMenu removes a menu and all its items.
func (r *PostgresRepository) DeleteMenu(ctx context.Context, id uuid.UUID) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	return database.InTx(ctx, conn, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `DELETE FROM hatamoto_menus WHERE id = $1`, id)
		if err != nil {
			return fmt.Errorf("failed to delete menu: %w", err)
		}
		if result.RowsAffected() == 0 {
			return ErrMenuNotFound
		}
		return refindex.DeleteUserTx(ctx, tx, refindex.KindMenuItem, id.String())
	})
}

// CreateMenuItem inserts a new menu item.
func (r *PostgresRepository) CreateMenuItem(ctx context.Context, menuID uuid.UUID, input *CreateMenuItemInput) (*MenuItem, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	id := uuid.New()
	now := time.Now()

	// Calculate position if not provided
	position := 0
	if input.Position != nil {
		position = *input.Position
	} else {
		// Get max position for the parent
		var maxPos *int
		posQuery := `SELECT MAX(position) FROM hatamoto_menu_items WHERE menu_id = $1 AND parent_id IS NOT DISTINCT FROM $2`
		if err := conn.QueryRow(ctx, posQuery, menuID, input.ParentID).Scan(&maxPos); err != nil {
			return nil, fmt.Errorf("read the last menu position: %w", err)
		}
		if maxPos != nil {
			position = *maxPos + 1
		}
	}

	query := `
		INSERT INTO hatamoto_menu_items (
			id, menu_id, parent_id, label, link_type, entity_id, url,
			schema_slug, position, open_in_new_tab, css_classes, attrs, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id, menu_id, parent_id, label, link_type, entity_id, url,
		          schema_slug, position, open_in_new_tab, css_classes, attrs, created_at, updated_at
	`

	var attrs MenuItemAttrs
	if input.Attrs != nil {
		attrs = *input.Attrs
	}
	attrsJSON, err := encodeAttrs(attrs)
	if err != nil {
		return nil, err
	}

	var item MenuItem
	var rawAttrs []byte
	err = database.InTx(ctx, conn, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, query,
			id, menuID, input.ParentID, input.Label, input.LinkType,
			input.EntityID, input.URL, input.SchemaSlug, position, input.OpenInNewTab,
			input.CSSClasses, attrsJSON, now, now,
		).Scan(
			&item.ID, &item.MenuID, &item.ParentID, &item.Label, &item.LinkType,
			&item.EntityID, &item.URL, &item.SchemaSlug, &item.Position, &item.OpenInNewTab,
			&item.CSSClasses, &rawAttrs, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return fmt.Errorf("failed to create menu item: %w", err)
		}
		if err := touchMenu(ctx, tx, menuID); err != nil {
			return err
		}
		return refindex.SyncMenuTx(ctx, tx, menuID)
	})
	if err != nil {
		return nil, err
	}
	item.Attrs = decodeAttrs(rawAttrs)

	// Fetch entity info if linked
	if item.EntityID != nil {
		r.populateEntityInfo(ctx, conn, &item)
	}

	return &item, nil
}

// GetMenuItemByID retrieves a menu item by ID.
func (r *PostgresRepository) GetMenuItemByID(ctx context.Context, id uuid.UUID) (*MenuItem, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, menu_id, parent_id, label, link_type, entity_id, url,
		       schema_slug, position, open_in_new_tab, css_classes, attrs, created_at, updated_at
		FROM hatamoto_menu_items
		WHERE id = $1
	`

	var item MenuItem
	var rawAttrs []byte
	err = conn.QueryRow(ctx, query, id).Scan(
		&item.ID, &item.MenuID, &item.ParentID, &item.Label, &item.LinkType,
		&item.EntityID, &item.URL, &item.SchemaSlug, &item.Position, &item.OpenInNewTab,
		&item.CSSClasses, &rawAttrs, &item.CreatedAt, &item.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMenuItemNotFound
		}
		return nil, fmt.Errorf("failed to get menu item: %w", err)
	}
	item.Attrs = decodeAttrs(rawAttrs)

	if item.EntityID != nil {
		r.populateEntityInfo(ctx, conn, &item)
	}

	return &item, nil
}

// UpdateMenuItem modifies a menu item.
func (r *PostgresRepository) UpdateMenuItem(ctx context.Context, id uuid.UUID, input *UpdateMenuItemInput) (*MenuItem, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		UPDATE hatamoto_menu_items
		SET parent_id = COALESCE($2, parent_id),
		    label = COALESCE($3, label),
		    link_type = COALESCE($4::text, link_type),
		    entity_id = CASE WHEN $4::text = 'none' THEN NULL ELSE COALESCE($5, entity_id) END,
		    url = CASE WHEN $4::text = 'none' THEN NULL ELSE COALESCE($6, url) END,
		    schema_slug = CASE WHEN $4::text = 'none' THEN NULL ELSE COALESCE($7, schema_slug) END,
		    position = COALESCE($8, position),
		    open_in_new_tab = COALESCE($9, open_in_new_tab),
		    css_classes = COALESCE($10, css_classes),
		    attrs = COALESCE($11::jsonb, attrs),
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, menu_id, parent_id, label, link_type, entity_id, url,
		          schema_slug, position, open_in_new_tab, css_classes, attrs, created_at, updated_at
	`

	var attrsJSON *string
	if input.Attrs != nil {
		j, err := encodeAttrs(*input.Attrs)
		if err != nil {
			return nil, err
		}
		attrsJSON = &j
	}

	var item MenuItem
	var rawAttrs []byte
	err = database.InTx(ctx, conn, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, query,
			id, input.ParentID, input.Label, input.LinkType, input.EntityID,
			input.URL, input.SchemaSlug, input.Position, input.OpenInNewTab, input.CSSClasses, attrsJSON,
		).Scan(
			&item.ID, &item.MenuID, &item.ParentID, &item.Label, &item.LinkType,
			&item.EntityID, &item.URL, &item.SchemaSlug, &item.Position, &item.OpenInNewTab,
			&item.CSSClasses, &rawAttrs, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMenuItemNotFound
			}
			return fmt.Errorf("failed to update menu item: %w", err)
		}
		if err := touchMenu(ctx, tx, item.MenuID); err != nil {
			return err
		}
		return refindex.SyncMenuTx(ctx, tx, item.MenuID)
	})
	if err != nil {
		return nil, err
	}
	item.Attrs = decodeAttrs(rawAttrs)

	if item.EntityID != nil {
		r.populateEntityInfo(ctx, conn, &item)
	}

	return &item, nil
}

// DeleteMenuItem removes a menu item and reassigns children to parent.
func (r *PostgresRepository) DeleteMenuItem(ctx context.Context, id uuid.UUID) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	tx, err := database.Begin(ctx, conn)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Get the item's parent_id
	var parentID *uuid.UUID
	var menuID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT parent_id, menu_id FROM hatamoto_menu_items WHERE id = $1`, id).Scan(&parentID, &menuID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMenuItemNotFound
		}
		return fmt.Errorf("failed to get menu item: %w", err)
	}

	// Move children to the deleted item's parent
	_, err = tx.Exec(ctx, `UPDATE hatamoto_menu_items SET parent_id = $1 WHERE parent_id = $2`, parentID, id)
	if err != nil {
		return fmt.Errorf("failed to reassign children: %w", err)
	}

	// Delete the item
	result, err := tx.Exec(ctx, `DELETE FROM hatamoto_menu_items WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("failed to delete menu item: %w", err)
	}

	if result.RowsAffected() == 0 {
		return ErrMenuItemNotFound
	}
	if err := touchMenu(ctx, tx, menuID); err != nil {
		return err
	}
	if err := refindex.SyncMenuTx(ctx, tx, menuID); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

// GetMenuWithItems retrieves a menu with all items in nested structure.
func (r *PostgresRepository) GetMenuWithItems(ctx context.Context, menuID uuid.UUID) (*Menu, error) {
	// Load the menu before taking the items conn: GetMenuByID acquires its own,
	// and holding both can deadlock a saturated pool.
	menu, err := r.GetMenuByID(ctx, menuID)
	if err != nil {
		return nil, err
	}

	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	// Get all items for the menu with entity info
	query := "SELECT " + menuItemColumns + `
		WHERE mi.menu_id = $1
		ORDER BY mi.position ASC
	`

	rows, err := conn.Query(ctx, contentsource.Shadow(ctx, query), menuID)
	if err != nil {
		return nil, fmt.Errorf("failed to get menu items: %w", err)
	}
	defer rows.Close()

	items, itemMap, err := scanMenuItems(rows)
	if err != nil {
		return nil, err
	}

	rootItems := buildMenuTree(items, itemMap)
	menu.Items = rootItems
	return menu, nil
}

// menuItemColumns is the select list (with the entity joins) scanMenuItems reads.
const menuItemColumns = `
		mi.id, mi.menu_id, mi.parent_id, mi.label, mi.link_type,
		mi.entity_id, mi.url, mi.schema_slug, mi.position, mi.open_in_new_tab,
		mi.css_classes, mi.attrs, mi.created_at, mi.updated_at,
		e.slug AS entity_slug, e.name AS entity_name, es.slug AS entity_schema_slug
	FROM hatamoto_menu_items mi
	LEFT JOIN hatamoto_entities e ON mi.entity_id = e.id AND e.status <> 'trashed'
	LEFT JOIN hatamoto_entity_schemas es ON e.schema_id = es.id`

// scanMenuItems reads the rows of a menuItemColumns query into a flat list in
// row order, plus an index by id.
func scanMenuItems(rows pgx.Rows) ([]*MenuItem, map[uuid.UUID]*MenuItem, error) {
	itemMap := make(map[uuid.UUID]*MenuItem)
	var items []*MenuItem
	for rows.Next() {
		item := &MenuItem{}
		var rawAttrs []byte
		if err := rows.Scan(
			&item.ID, &item.MenuID, &item.ParentID, &item.Label, &item.LinkType,
			&item.EntityID, &item.URL, &item.SchemaSlug, &item.Position, &item.OpenInNewTab,
			&item.CSSClasses, &rawAttrs, &item.CreatedAt, &item.UpdatedAt,
			&item.EntitySlug, &item.EntityName, &item.EntitySchemaSlug,
		); err != nil {
			return nil, nil, fmt.Errorf("failed to scan menu item: %w", err)
		}
		item.Attrs = decodeAttrs(rawAttrs)
		item.Children = []*MenuItem{}
		itemMap[item.ID] = item
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return items, itemMap, nil
}

// buildMenuTree nests items under their parents and returns the roots, both in
// the order of items.
func buildMenuTree(items []*MenuItem, itemMap map[uuid.UUID]*MenuItem) []*MenuItem {
	var rootItems []*MenuItem
	for _, item := range items {
		if item.ParentID == nil {
			rootItems = append(rootItems, item)
		} else if parent, ok := itemMap[*item.ParentID]; ok {
			parent.Children = append(parent.Children, item)
		}
	}
	return rootItems
}

// GetMenusWithItemsByLocations loads the menu at each location (the oldest, as
// GetMenuByLocation picks it) with its item tree: no statement for no
// locations, one when none of them has a menu, else two, on one connection.
func (r *PostgresRepository) GetMenusWithItemsByLocations(ctx context.Context, locations []string) (map[string]*Menu, error) {
	out := map[string]*Menu{}
	if len(locations) == 0 {
		return out, nil
	}
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	menuRows, err := conn.Query(ctx, contentsource.Shadow(ctx, `
		SELECT DISTINCT ON (location) id, name, slug, location, created_at, updated_at
		FROM hatamoto_menus
		WHERE location = ANY($1)
		ORDER BY location, created_at, id
	`), locations)
	if err != nil {
		return nil, fmt.Errorf("failed to get menus: %w", err)
	}
	defer menuRows.Close()
	byID := map[uuid.UUID]*Menu{}
	var ids []uuid.UUID
	for menuRows.Next() {
		m := &Menu{}
		if err := menuRows.Scan(&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan menu: %w", err)
		}
		byID[m.ID] = m
		ids = append(ids, m.ID)
		if m.Location != nil {
			out[*m.Location] = m
		}
	}
	if err := menuRows.Err(); err != nil {
		return nil, err
	}
	menuRows.Close()
	if len(ids) == 0 {
		return out, nil
	}

	rows, err := conn.Query(ctx, contentsource.Shadow(ctx, "SELECT "+menuItemColumns+`
		WHERE mi.menu_id = ANY($1)
		ORDER BY mi.position ASC
	`), ids)
	if err != nil {
		return nil, fmt.Errorf("failed to get menu items: %w", err)
	}
	defer rows.Close()
	items, itemMap, err := scanMenuItems(rows)
	if err != nil {
		return nil, err
	}
	perMenu := map[uuid.UUID][]*MenuItem{}
	for _, it := range items {
		perMenu[it.MenuID] = append(perMenu[it.MenuID], it)
	}
	for id, m := range byID {
		m.Items = buildMenuTree(perMenu[id], itemMap)
	}
	return out, nil
}

// ReorderItems updates positions and parent relationships for multiple items.
func (r *PostgresRepository) ReorderItems(ctx context.Context, menuID uuid.UUID, items []ReorderInput) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	tx, err := database.Begin(ctx, conn)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	for _, item := range items {
		_, err := tx.Exec(ctx,
			`UPDATE hatamoto_menu_items SET parent_id = $1, position = $2, updated_at = NOW() WHERE id = $3 AND menu_id = $4`,
			item.ParentID, item.Position, item.ID, menuID,
		)
		if err != nil {
			return fmt.Errorf("failed to update item position: %w", err)
		}
	}
	if err := touchMenu(ctx, tx, menuID); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

// touchMenu moves the menu's updated_at: an item edit is an edit of the menu,
// and a changeset revert compares that timestamp to see whether the menu moved.
func touchMenu(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, menuID uuid.UUID) error {
	if _, err := q.Exec(ctx, `UPDATE hatamoto_menus SET updated_at = NOW() WHERE id = $1`, menuID); err != nil {
		return fmt.Errorf("failed to touch menu: %w", err)
	}
	return nil
}

// populateEntityInfo fetches entity slug and name for a menu item.
func (r *PostgresRepository) populateEntityInfo(ctx context.Context, conn *pgxpool.Conn, item *MenuItem) {
	if item.EntityID == nil {
		return
	}

	var slug, name string
	err := conn.QueryRow(ctx,
		`SELECT slug, name FROM hatamoto_entities WHERE id = $1 AND status <> 'trashed'`,
		*item.EntityID,
	).Scan(&slug, &name)

	if err == nil {
		item.EntitySlug = &slug
		item.EntityName = &name
	}
}

// isPgUniqueViolation checks if an error is a PostgreSQL unique constraint violation.
func isPgUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return containsString(errStr, "duplicate key") || containsString(errStr, "23505")
}

func containsString(s, substr string) bool {
	return strings.Contains(s, substr)
}

// ReplaceMenu implements Repository. The menu row is locked for the whole
// call, so concurrent replacements run one after the other. With
// fields.TakeLocation a changed location is taken from its previous holder.
func (r *PostgresRepository) ReplaceMenu(ctx context.Context, id uuid.UUID, fields *UpdateMenuInput, items []ReplaceItem) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		// The location lock comes first, so every writer takes the locks in the same order.
		if loc := locationArg(fieldsLocation(fields)); loc != "" {
			if err := lockLocation(ctx, tx, loc); err != nil {
				return err
			}
		}
		var locked uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM hatamoto_menus WHERE id = $1 FOR UPDATE`, id).Scan(&locked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMenuNotFound
			}
			return fmt.Errorf("failed to lock menu: %w", err)
		}
		if fields != nil && (fields.Name != nil || fields.Location != nil) {
			if loc := locationArg(fields.Location); loc != "" {
				if err := moveLocation(ctx, tx, fields.TakeLocation, loc, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE hatamoto_menus SET name = COALESCE($2, name), location = COALESCE($3, location), updated_at = NOW() WHERE id = $1`,
				id, fields.Name, fields.Location); err != nil {
				return fmt.Errorf("failed to update menu: %w", err)
			}
		}
		if items == nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_menu_items WHERE menu_id = $1`, id); err != nil {
			return fmt.Errorf("failed to clear menu items: %w", err)
		}
		if err := insertItems(ctx, tx, id, items); err != nil {
			return err
		}
		return refindex.SyncMenuTx(ctx, tx, id)
	})
}

func fieldsLocation(fields *UpdateMenuInput) *string {
	if fields == nil {
		return nil
	}
	return fields.Location
}

// insertItems writes items (Parent indexes refer to earlier entries) to a menu.
func insertItems(ctx context.Context, tx pgx.Tx, menuID uuid.UUID, items []ReplaceItem) error {
	ids := make([]uuid.UUID, len(items))
	next := map[int]int{} // position per parent index
	for i, it := range items {
		ids[i] = uuid.New()
		var parent *uuid.UUID
		if it.Parent >= 0 {
			parent = &ids[it.Parent]
		}
		pos := next[it.Parent]
		next[it.Parent]++
		attrsJSON, err := encodeAttrs(it.Attrs)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO hatamoto_menu_items (id, menu_id, parent_id, label, link_type, entity_id, url, schema_slug, position, open_in_new_tab, css_classes, attrs, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb, NOW(), NOW())`,
			ids[i], menuID, parent, it.Label, it.LinkType, it.EntityID, it.URL, it.SchemaSlug, pos, it.OpenInNewTab, it.CSSClasses, attrsJSON)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23503" {
				return ErrEntityMissing
			}
			return fmt.Errorf("failed to create menu item: %w", err)
		}
	}
	return nil
}

// EnsureMenuAtLocation implements Repository.
func (r *PostgresRepository) EnsureMenuAtLocation(ctx context.Context, in EnsureInput) (*Menu, bool, error) {
	var m Menu
	created := false
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockLocation(ctx, tx, in.Location); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			SELECT id, name, slug, location, created_at, updated_at
			FROM hatamoto_menus WHERE location = $1 ORDER BY created_at, id LIMIT 1`, in.Location).Scan(
			&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("failed to look up menu location: %w", err)
		}

		slug, err := freeSlug(ctx, tx, in.Slug)
		if err != nil {
			return err
		}
		id := uuid.New()
		if err := tx.QueryRow(ctx, `
			INSERT INTO hatamoto_menus (id, name, slug, location, created_at, updated_at)
			VALUES ($1, $2, $3, $4, NOW(), NOW())
			RETURNING id, name, slug, location, created_at, updated_at`,
			id, in.Name, slug, in.Location).Scan(
			&m.ID, &m.Name, &m.Slug, &m.Location, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return fmt.Errorf("failed to create menu: %w", err)
		}
		created = true
		return insertItems(ctx, tx, id, in.Items)
	})
	if err != nil {
		return nil, false, err
	}
	return &m, created, nil
}

// freeSlug is slug when no menu uses it, else slug-menu, slug-2, ... slug-5.
func freeSlug(ctx context.Context, tx pgx.Tx, slug string) (string, error) {
	candidates := []string{slug, slug + "-menu", slug + "-2", slug + "-3", slug + "-4", slug + "-5"}
	for _, c := range candidates {
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_menus WHERE slug = $1)`, c).Scan(&taken); err != nil {
			return "", fmt.Errorf("failed to check menu slug: %w", err)
		}
		if !taken {
			return c, nil
		}
	}
	return "", ErrSlugAlreadyExists
}

// encodeAttrs is the jsonb text stored in the attrs column.
func encodeAttrs(a MenuItemAttrs) (string, error) {
	b, err := jsonx.Marshal(a)
	if err != nil {
		return "", fmt.Errorf("encode menu item attrs: %w", err)
	}
	return string(b), nil
}

// decodeAttrs reads the attrs column; an unreadable value reads as no settings
// rather than failing the whole menu.
func decodeAttrs(raw []byte) MenuItemAttrs {
	var a MenuItemAttrs
	if len(raw) > 0 {
		_ = jsonx.Unmarshal(raw, &a, jsonx.StoredLoose)
	}
	return a
}
