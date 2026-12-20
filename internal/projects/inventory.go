package projects

import (
	"net/http"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/platform"
)

func (h Handler) inventory(w http.ResponseWriter, r *http.Request) {
	if h.Inventory != nil {
		items, err := h.Inventory(r.Context())
		if err == nil {
			if items == nil {
				items = []platform.InventoryItem{}
			}
			api.JSON(w, http.StatusOK, items)
			return
		}
	}
	api.Error(w, http.StatusServiceUnavailable, "the Linux runtime inventory is unavailable")
}
