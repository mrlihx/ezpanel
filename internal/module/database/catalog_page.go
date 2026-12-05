package database

import (
	"context"
	"ezpanel/internal/response"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type catalogWindow struct {
	offset, limit int
	keyword       string
}

func (m *Module) databaseCatalog(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	engine := c.Param("engine")
	if engine != "mysql" && engine != "postgresql" && engine != "mongodb" {
		response.FailEvent(c, response.Invalid, "api.unsupported_database_type")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	keyword := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
	list := make([]gin.H, 0, size)
	failed := []gin.H{}
	seen := map[string]bool{}
	total := 0
	for _, id := range c.QueryArray("instance") {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		window := catalogWindow{max(0, (page-1)*size-total), size - len(list), keyword}
		rows, count, err := m.readDatabaseCatalog(ctx, engine, id, &window)
		if err != nil {
			failed = append(failed, gin.H{"instanceId": id, "message": response.Summary(err.Error())})
			continue
		}
		total += count
		for _, row := range rows {
			row["instanceId"] = id
			list = append(list, row)
		}
	}
	response.OK(c, gin.H{"list": list, "total": total, "failed": failed})
}

func (m *Module) readDatabaseCatalog(ctx context.Context, engine, id string, window *catalogWindow) ([]gin.H, int, error) {
	switch engine {
	case "mysql":
		server, err := m.server(id)
		if err != nil {
			return nil, 0, err
		}
		db, err := m.connect(ctx, server, false)
		if err != nil {
			return nil, 0, err
		}
		defer db.Close()
		return m.mysqlDatabaseRows(ctx, db, id, window)
	case "postgresql":
		return m.postgresDatabaseRows(ctx, id, window)
	default:
		return m.mongoCatalogRows(ctx, id, window)
	}
}
