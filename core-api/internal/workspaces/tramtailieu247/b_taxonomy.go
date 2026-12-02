// Package tramtailieu247 (taxonomy.go) — Nhóm B: Danh mục / Taxonomy (B1-B4).
package tramtailieu247

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// taxonomyTypeToLevel map "?type=" của LIST_TAXONOMY (level|subject|document_type) sang
// cấp (level) 1/2/3 lưu trong bảng — đúng thứ tự "Bậc học -> Môn/Chuyên ngành -> Loại tài liệu".
var taxonomyTypeToLevel = map[string]int{"level": 1, "subject": 2, "document_type": 3}

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS taxonomy_nodes (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			name       VARCHAR(255) NOT NULL,
			slug       VARCHAR(255) NOT NULL,
			level      SMALLINT NOT NULL CHECK (level IN (1,2,3)),
			parent_id  UUID REFERENCES taxonomy_nodes(id) ON DELETE RESTRICT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS taxonomy_nodes_parent_idx ON taxonomy_nodes (parent_id);
		CREATE UNIQUE INDEX IF NOT EXISTS taxonomy_nodes_parent_slug_key
			ON taxonomy_nodes (COALESCE(parent_id::text, ''), slug);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_TAXONOMY", HTTPMethod: "GET", RoutePath: "/taxonomy",
		Description: "Lấy cây danh mục 3 cấp để dựng filter/menu.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"id": "uuid", "level": 1, "name": "THPT", "parent_id": nil, "children": []interface{}{},
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo danh mục."}},
		Handler:   handleListTaxonomy,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CREATE_TAXONOMY_NODE", HTTPMethod: "POST", RoutePath: "/admin/taxonomy",
		Description: "Tạo node danh mục mới.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "name", In: "body", Type: "string", Required: true, MaxLength: 255},
			{Name: "level", In: "body", Type: "number", Required: true},
			{Name: "parent_id", In: "body", Type: "string"},
		},
		SuccessSample: map[string]interface{}{"id": "uuid", "name": "Vật lý", "level": 2, "parent_id": "thpt"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo tạo danh mục."}},
		Handler:       handleCreateTaxonomyNode,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_TAXONOMY_NODE", HTTPMethod: "PUT", RoutePath: "/admin/taxonomy/:id",
		Description: "Sửa node danh mục.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "name", In: "body", Type: "string", MaxLength: 255},
			{Name: "parent_id", In: "body", Type: "string"},
		},
		SuccessSample: map[string]interface{}{"id": "uuid", "name": "Vật lý", "level": 2, "parent_id": "thpt"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo sửa danh mục."}},
		Handler:       handleUpdateTaxonomyNode,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_TAXONOMY_NODE", HTTPMethod: "DELETE", RoutePath: "/admin/taxonomy/:id",
		Description: "Xóa node danh mục (từ chối nếu đang có tài liệu sử dụng).", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"deleted": true},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_TAXONOMY_IN_USE", HTTPStatus: 409, Message: "Không thể xóa danh mục đang có tài liệu sử dụng."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo xóa danh mục."}},
		Handler:   handleDeleteTaxonomyNode,
	})
}

type taxonomyNode struct {
	ID       string
	Name     string
	Level    int
	ParentID *string
}

func handleListTaxonomy(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	typeFilter := c.Query("type")

	var rows pgx.Rows
	var err error
	if lvl, ok := taxonomyTypeToLevel[typeFilter]; ok {
		rows, err = tx.Query(c.Context(), `SELECT id, name, level, parent_id FROM taxonomy_nodes WHERE level = $1 ORDER BY name`, lvl)
	} else {
		rows, err = tx.Query(c.Context(), `SELECT id, name, level, parent_id FROM taxonomy_nodes ORDER BY level, name`)
	}
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	all := []taxonomyNode{}
	for rows.Next() {
		var n taxonomyNode
		if err := rows.Scan(&n.ID, &n.Name, &n.Level, &n.ParentID); err != nil {
			return nil, apperrors.ErrInternal
		}
		all = append(all, n)
	}

	if _, ok := taxonomyTypeToLevel[typeFilter]; ok {
		items := make([]map[string]interface{}, 0, len(all))
		for _, n := range all {
			items = append(items, taxonomyNodeFlat(n))
		}
		return map[string]interface{}{"items": items}, nil
	}

	return map[string]interface{}{"items": buildTaxonomyTree(all, nil)}, nil
}

func taxonomyNodeFlat(n taxonomyNode) map[string]interface{} {
	var parentID interface{}
	if n.ParentID != nil {
		parentID = *n.ParentID
	}
	return map[string]interface{}{"id": n.ID, "level": n.Level, "name": n.Name, "parent_id": parentID}
}

// buildTaxonomyTree dựng cây đệ quy từ danh sách phẳng — parentID nil nghĩa là lấy node gốc
// (level 1, parent_id IS NULL).
func buildTaxonomyTree(all []taxonomyNode, parentID *string) []map[string]interface{} {
	items := []map[string]interface{}{}
	for _, n := range all {
		if !sameParent(n.ParentID, parentID) {
			continue
		}
		node := taxonomyNodeFlat(n)
		node["children"] = buildTaxonomyTree(all, &n.ID)
		items = append(items, node)
	}
	return items
}

func sameParent(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func handleCreateTaxonomyNode(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin, roleEditor); aerr != nil {
		return nil, aerr
	}
	name := stringField(body, "name")
	levelF, _ := numberField(body, "level")
	level := int(levelF)
	if level < 1 || level > 3 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "level phải là 1, 2 hoặc 3.")
	}
	var parentID interface{}
	if level > 1 {
		pid := stringField(body, "parent_id")
		if pid == "" {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "parent_id là bắt buộc khi level > 1.")
		}
		parentID = pid
	}

	var id string
	row := tx.QueryRow(c.Context(),
		`INSERT INTO taxonomy_nodes (name, slug, level, parent_id) VALUES ($1,$2,$3,$4) RETURNING id`,
		name, slugify(name), level, parentID)
	if err := row.Scan(&id); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"id": id, "name": name, "level": level, "parent_id": parentID}, nil
}

func handleUpdateTaxonomyNode(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin, roleEditor); aerr != nil {
		return nil, aerr
	}
	id := workspaces.PathParam(c, "id")

	if name, ok := body["name"].(string); ok && name != "" {
		if _, err := tx.Exec(c.Context(), `UPDATE taxonomy_nodes SET name = $1, slug = $2 WHERE id = $3`, name, slugify(name), id); err != nil {
			return nil, apperrors.ErrInternal
		}
	}
	if pid, ok := body["parent_id"].(string); ok && pid != "" {
		if _, err := tx.Exec(c.Context(), `UPDATE taxonomy_nodes SET parent_id = $1 WHERE id = $2`, pid, id); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	var n taxonomyNode
	row := tx.QueryRow(c.Context(), `SELECT id, name, level, parent_id FROM taxonomy_nodes WHERE id = $1`, id)
	if err := row.Scan(&n.ID, &n.Name, &n.Level, &n.ParentID); err != nil {
		return nil, apperrors.ErrNotFound
	}
	return taxonomyNodeFlat(n), nil
}

func handleDeleteTaxonomyNode(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin, roleEditor); aerr != nil {
		return nil, aerr
	}
	id := workspaces.PathParam(c, "id")

	var inUse bool
	if err := tx.QueryRow(c.Context(), `
		SELECT EXISTS(SELECT 1 FROM documents WHERE level_id = $1 OR subject_id = $1 OR document_type_id = $1)`, id).Scan(&inUse); err != nil {
		return nil, apperrors.ErrInternal
	}
	if inUse {
		return nil, apperrors.New(409, "TRAM_TAXONOMY_IN_USE", "Không thể xóa danh mục đang có tài liệu sử dụng.")
	}

	tag, err := tx.Exec(c.Context(), `DELETE FROM taxonomy_nodes WHERE id = $1`, id)
	if err != nil {
		if workspaces.IsForeignKeyViolation(err) {
			return nil, apperrors.New(409, "TRAM_TAXONOMY_IN_USE", "Không thể xóa danh mục đang có tài liệu sử dụng.")
		}
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, apperrors.ErrNotFound
	}
	return map[string]interface{}{"deleted": true}, nil
}
