package sqlite

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bluebricks-co/briccolo/pkg/parser"
	_ "modernc.org/sqlite"
)

const (
	nodeColumns = "id, type, label, properties_json, file_path, start_line, end_line"
	edgeColumns = "id, source_id, target_id, type, properties_json, is_cycle"
	pageColumns = "id, node_id, parent_id, content, depth, start_line, end_line"
)

// FileRecord tracks the indexed state for a file.
type FileRecord struct {
	Path   string
	Hash   string
	Parser string
}

//go:embed schema.sql
var schema string

// Store is a SQLite-backed graph store.
type Store struct {
	db *sql.DB
}

// DefaultDBPath returns the standard location for the graph database for a given repo.
func DefaultDBPath(repoPath string) (string, error) {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return "", fmt.Errorf("abs path %s: %w", repoPath, err)
	}

	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(abs)))[:12]
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("user home dir: %w", err)
	}

	return filepath.Join(home, ".briccolo", hash, "graph.db"), nil
}

// Open opens (or creates) a SQLite database at path and applies the schema.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}

	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable WAL: %w", err)
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) withTx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	return nil
}

func (s *Store) GetFile(filePath string) (*FileRecord, error) {
	var record FileRecord
	err := s.db.QueryRow(`SELECT path, hash, parser FROM files WHERE path = ?`, filePath).
		Scan(&record.Path, &record.Hash, &record.Parser)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get file %s: %w", filePath, err)
	}

	return &record, nil
}

func (s *Store) ListFiles() ([]FileRecord, error) {
	rows, err := s.db.Query(`SELECT path, hash, parser FROM files ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	defer rows.Close()

	var records []FileRecord
	for rows.Next() {
		var record FileRecord
		if err := rows.Scan(&record.Path, &record.Hash, &record.Parser); err != nil {
			return nil, fmt.Errorf("scan file record: %w", err)
		}
		records = append(records, record)
	}

	return records, rows.Err()
}

func (s *Store) UpsertFile(filePath, hash, parserName string) error {
	_, err := s.db.Exec(
		`INSERT INTO files(id, path, hash, parser) VALUES(?,?,?,?)
         ON CONFLICT(path) DO UPDATE SET hash=excluded.hash, parser=excluded.parser, last_indexed_at=CURRENT_TIMESTAMP`,
		filePath, filePath, hash, parserName,
	)
	if err != nil {
		return fmt.Errorf("upsert file %s: %w", filePath, err)
	}
	return nil
}

func (s *Store) DeleteFile(filePath string) error {
	return s.withTx(func(tx *sql.Tx) error {
		nodeIDs, err := queryFileNodeIDs(tx, filePath)
		if err != nil {
			return err
		}

		for _, nodeID := range nodeIDs {
			if err := deleteNodeGraphData(tx, nodeID); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(`DELETE FROM nodes WHERE file_path = ?`, filePath); err != nil {
			return fmt.Errorf("delete nodes for file %s: %w", filePath, err)
		}
		if _, err := tx.Exec(`DELETE FROM files WHERE path = ?`, filePath); err != nil {
			return fmt.Errorf("delete file %s: %w", filePath, err)
		}

		return nil
	})
}

func (s *Store) WriteNodes(nodes []parser.Node) error {
	if len(nodes) == 0 {
		return nil
	}

	return s.withTx(func(tx *sql.Tx) error {
		return writeNodes(tx, nodes)
	})
}

func (s *Store) WriteEdges(edges []parser.Edge) error {
	if len(edges) == 0 {
		return nil
	}

	return s.withTx(func(tx *sql.Tx) error {
		return writeEdges(tx, edges)
	})
}

func (s *Store) ReplaceEdges(edges []parser.Edge) error {
	return s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM edges`); err != nil {
			return fmt.Errorf("clear edges: %w", err)
		}
		return writeEdges(tx, edges)
	})
}

func (s *Store) WritePages(pages []parser.PageNode) error {
	if len(pages) == 0 {
		return nil
	}

	return s.withTx(func(tx *sql.Tx) error {
		return writePages(tx, pages)
	})
}

func (s *Store) FindResources(resourceType, name string) ([]parser.Node, error) {
	var (
		query strings.Builder
		args  []any
	)

	query.WriteString("SELECT " + nodeColumns + " FROM nodes WHERE 1=1")

	if resourceType != "" {
		query.WriteString(` AND (type = ? OR json_extract(NULLIF(properties_json, ''), '$.resource_type') = ?)`)
		args = append(args, resourceType, resourceType)
	}
	if name != "" {
		pattern := "%" + strings.ToLower(name) + "%"
		query.WriteString(` AND (
            lower(label) LIKE ?
            OR lower(COALESCE(json_extract(NULLIF(properties_json, ''), '$.resource_name'), '')) LIKE ?
        )`)
		args = append(args, pattern, pattern)
	}

	rows, err := s.db.Query(query.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("query resources: %w", err)
	}
	defer rows.Close()

	return scanNodes(rows)
}

func (s *Store) GetDependencies(nodeID string) ([]parser.Node, error) {
	rows, err := s.db.Query(`
        WITH RECURSIVE deps(id, type, label, properties_json, file_path, start_line, end_line, depth) AS (
            SELECT n.id, n.type, n.label, n.properties_json, n.file_path, n.start_line, n.end_line, 0
            FROM nodes n JOIN edges e ON n.id = e.target_id
            WHERE e.source_id = ? AND e.type = 'DEPENDS_ON'
            UNION ALL
            SELECT n.id, n.type, n.label, n.properties_json, n.file_path, n.start_line, n.end_line, d.depth+1
            FROM nodes n JOIN edges e ON n.id = e.target_id
            JOIN deps d ON e.source_id = d.id
            WHERE d.depth < 20 AND e.type = 'DEPENDS_ON'
        )
        SELECT DISTINCT id, type, label, properties_json, file_path, start_line, end_line FROM deps
    `, nodeID)
	if err != nil {
		return nil, fmt.Errorf("query dependencies for %s: %w", nodeID, err)
	}
	defer rows.Close()

	return scanNodes(rows)
}

func (s *Store) GetBlastRadius(nodeID string) ([]parser.Node, error) {
	rows, err := s.db.Query(`
        WITH RECURSIVE blast(id, type, label, properties_json, file_path, start_line, end_line, depth) AS (
            SELECT n.id, n.type, n.label, n.properties_json, n.file_path, n.start_line, n.end_line, 0
            FROM nodes n JOIN edges e ON n.id = e.source_id
            WHERE e.target_id = ? AND e.type = 'DEPENDS_ON'
            UNION ALL
            SELECT n.id, n.type, n.label, n.properties_json, n.file_path, n.start_line, n.end_line, b.depth+1
            FROM nodes n JOIN edges e ON n.id = e.source_id
            JOIN blast b ON e.target_id = b.id
            WHERE b.depth < 20 AND e.type = 'DEPENDS_ON'
        )
        SELECT DISTINCT id, type, label, properties_json, file_path, start_line, end_line FROM blast
    `, nodeID)
	if err != nil {
		return nil, fmt.Errorf("query blast radius for %s: %w", nodeID, err)
	}
	defer rows.Close()

	return scanNodes(rows)
}

func (s *Store) GetCodeLocation(nodeID string) (*parser.Node, error) {
	row := s.db.QueryRow(`SELECT `+nodeColumns+` FROM nodes WHERE id = ?`, nodeID)
	node, err := scanNode(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get node %s: %w", nodeID, err)
	}
	return node, nil
}

func (s *Store) GetPage(pageID string) (*parser.PageNode, error) {
	row := s.db.QueryRow(`SELECT `+pageColumns+` FROM pages WHERE id = ?`, pageID)
	page, err := scanPage(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get page %s: %w", pageID, err)
	}
	return page, nil
}

func (s *Store) GetPageChildren(parentID string) ([]parser.PageNode, error) {
	rows, err := s.db.Query(`SELECT `+pageColumns+` FROM pages WHERE parent_id = ? ORDER BY id`, parentID)
	if err != nil {
		return nil, fmt.Errorf("query page children for %s: %w", parentID, err)
	}
	defer rows.Close()

	return scanPages(rows)
}

func (s *Store) GetRootPages(nodeID string) ([]parser.PageNode, error) {
	rows, err := s.db.Query(`SELECT `+pageColumns+` FROM pages WHERE node_id = ? AND parent_id IS NULL ORDER BY id`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("query root pages for node %s: %w", nodeID, err)
	}
	defer rows.Close()

	return scanPages(rows)
}

func (s *Store) AllEdges() ([]parser.Edge, error) {
	rows, err := s.db.Query(`SELECT ` + edgeColumns + ` FROM edges ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query all edges: %w", err)
	}
	defer rows.Close()

	return scanEdges(rows)
}

func (s *Store) Search(query string) ([]parser.Node, error) {
	rows, err := s.db.Query(`
        SELECT n.id, n.type, n.label, n.properties_json, n.file_path, n.start_line, n.end_line
        FROM nodes n JOIN nodes_fts f ON n.id = f.id
        WHERE nodes_fts MATCH ?
        LIMIT 50
    `, query)
	if err != nil {
		return nil, fmt.Errorf("fts search query: %w", err)
	}
	defer rows.Close()

	return scanNodes(rows)
}

func queryFileNodeIDs(tx *sql.Tx, filePath string) ([]string, error) {
	rows, err := tx.Query(`SELECT id FROM nodes WHERE file_path = ?`, filePath)
	if err != nil {
		return nil, fmt.Errorf("query nodes for deletion: %w", err)
	}
	defer rows.Close()

	var nodeIDs []string
	for rows.Next() {
		var nodeID string
		if err := rows.Scan(&nodeID); err != nil {
			return nil, fmt.Errorf("scan node id for deletion: %w", err)
		}
		nodeIDs = append(nodeIDs, nodeID)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error: %w", err)
	}

	return nodeIDs, nil
}

func deleteNodeGraphData(tx *sql.Tx, nodeID string) error {
	if _, err := tx.Exec(`DELETE FROM pages WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("delete pages for node %s: %w", nodeID, err)
	}
	return nil
}

func writeNodes(tx *sql.Tx, nodes []parser.Node) error {
	stmt, err := tx.Prepare(`
        INSERT OR REPLACE INTO nodes(id, type, label, properties_json, file_path, start_line, end_line)
        VALUES (?,?,?,?,?,?,?)
    `)
	if err != nil {
		return fmt.Errorf("prepare node insert: %w", err)
	}
	defer stmt.Close()

	for _, node := range nodes {
		props, err := marshalProperties(node.Properties)
		if err != nil {
			return fmt.Errorf("marshal properties for node %s: %w", node.ID, err)
		}
		if _, err := stmt.Exec(node.ID, string(node.Type), node.Label, props, node.FilePath, node.StartLine, node.EndLine); err != nil {
			return fmt.Errorf("insert node %s: %w", node.ID, err)
		}
	}

	return nil
}

func writeEdges(tx *sql.Tx, edges []parser.Edge) error {
	stmt, err := tx.Prepare(`
        INSERT OR REPLACE INTO edges(id, source_id, target_id, type, properties_json, is_cycle)
        VALUES (?,?,?,?,?,?)
    `)
	if err != nil {
		return fmt.Errorf("prepare edge insert: %w", err)
	}
	defer stmt.Close()

	for _, edge := range edges {
		props, err := marshalProperties(edge.Properties)
		if err != nil {
			return fmt.Errorf("marshal properties for edge %s: %w", edge.ID, err)
		}
		if _, err := stmt.Exec(edge.ID, edge.SourceID, edge.TargetID, string(edge.Type), props, edge.IsCycle); err != nil {
			return fmt.Errorf("insert edge %s: %w", edge.ID, err)
		}
	}

	return nil
}

func writePages(tx *sql.Tx, pages []parser.PageNode) error {
	stmt, err := tx.Prepare(`
        INSERT OR REPLACE INTO pages(id, node_id, parent_id, content, depth, start_line, end_line)
        VALUES (?,?,?,?,?,?,?)
    `)
	if err != nil {
		return fmt.Errorf("prepare page insert: %w", err)
	}
	defer stmt.Close()

	for _, page := range pages {
		if _, err := stmt.Exec(page.ID, page.NodeID, nullString(page.ParentID), page.Content, page.Depth, page.StartLine, page.EndLine); err != nil {
			return fmt.Errorf("insert page %s: %w", page.ID, err)
		}
	}

	return nil
}

func marshalProperties(properties map[string]string) (string, error) {
	if properties == nil {
		return "", nil
	}

	data, err := json.Marshal(properties)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func unmarshalProperties(raw sql.NullString) (map[string]string, error) {
	if !raw.Valid || raw.String == "" {
		return nil, nil
	}

	var properties map[string]string
	if err := json.Unmarshal([]byte(raw.String), &properties); err != nil {
		return nil, fmt.Errorf("unmarshal properties: %w", err)
	}

	return properties, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanNode(scanner scanner) (*parser.Node, error) {
	var (
		node     parser.Node
		nodeType string
		rawProps sql.NullString
	)

	if err := scanner.Scan(&node.ID, &nodeType, &node.Label, &rawProps, &node.FilePath, &node.StartLine, &node.EndLine); err != nil {
		return nil, err
	}

	props, err := unmarshalProperties(rawProps)
	if err != nil {
		return nil, err
	}

	node.Type = parser.NodeType(nodeType)
	node.Properties = props
	return &node, nil
}

func scanNodes(rows *sql.Rows) ([]parser.Node, error) {
	var nodes []parser.Node
	for rows.Next() {
		node, err := scanNode(rows)
		if err != nil {
			return nil, fmt.Errorf("scan node: %w", err)
		}
		nodes = append(nodes, *node)
	}
	return nodes, rows.Err()
}

func scanEdge(scanner scanner) (*parser.Edge, error) {
	var (
		edge     parser.Edge
		edgeType string
		rawProps sql.NullString
	)

	if err := scanner.Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edgeType, &rawProps, &edge.IsCycle); err != nil {
		return nil, err
	}

	props, err := unmarshalProperties(rawProps)
	if err != nil {
		return nil, err
	}

	edge.Type = parser.EdgeType(edgeType)
	edge.Properties = props
	return &edge, nil
}

func scanEdges(rows *sql.Rows) ([]parser.Edge, error) {
	var edges []parser.Edge
	for rows.Next() {
		edge, err := scanEdge(rows)
		if err != nil {
			return nil, fmt.Errorf("scan edge: %w", err)
		}
		edges = append(edges, *edge)
	}
	return edges, rows.Err()
}

func scanPage(scanner scanner) (*parser.PageNode, error) {
	var (
		page     parser.PageNode
		parentID sql.NullString
	)

	if err := scanner.Scan(&page.ID, &page.NodeID, &parentID, &page.Content, &page.Depth, &page.StartLine, &page.EndLine); err != nil {
		return nil, err
	}

	page.ParentID = parentID.String
	return &page, nil
}

func scanPages(rows *sql.Rows) ([]parser.PageNode, error) {
	var pages []parser.PageNode
	for rows.Next() {
		page, err := scanPage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan page: %w", err)
		}
		pages = append(pages, *page)
	}
	return pages, rows.Err()
}

func nullString(value string) sql.NullString {
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}
