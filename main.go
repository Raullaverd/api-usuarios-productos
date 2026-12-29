package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
)

type Producto struct {
	ID             int64  `json:"id"`
	SKU            string `json:"sku"`
	Nombre         string `json:"nombre"`
	PrecioCentavos int64  `json:"precio_centavos"`
	Stock          int    `json:"stock"`
}

var productos = []Producto{
	{ID: 1, SKU: "PROD-001", Nombre: "Teclado", PrecioCentavos: 8500000, Stock: 10},
	{ID: 2, SKU: "PROD-002", Nombre: "Mouse", PrecioCentavos: 4500000, Stock: 25},
}
var siguienteID int64 = 3

func main() {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /productos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(productos)
	})

	mux.HandleFunc("POST /productos", func(w http.ResponseWriter, r *http.Request) {
		var nuevo Producto
		if err := json.NewDecoder(r.Body).Decode(&nuevo); err != nil {
			http.Error(w, "JSON inválido", http.StatusBadRequest)
			return
		}
		if nuevo.SKU == "" || nuevo.Nombre == "" || nuevo.PrecioCentavos < 0 || nuevo.Stock < 0 {
			http.Error(w, "datos inválidos", http.StatusBadRequest)
			return
		}
		nuevo.ID = siguienteID
		siguienteID++
		productos = append(productos, nuevo)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(nuevo)
	})

	mux.HandleFunc("GET /productos/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.Error(w, "id inválido", http.StatusBadRequest)
			return
		}
		for _, p := range productos {
			if p.ID == id {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(p)
				return
			}
		}
		http.Error(w, "producto no encontrado", http.StatusNotFound)
	})

	mux.HandleFunc("PUT /productos/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.Error(w, "id inválido", http.StatusBadRequest)
			return
		}
		var datos Producto
		if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
			http.Error(w, "JSON inválido", http.StatusBadRequest)
			return
		}
		if datos.SKU == "" || datos.Nombre == "" || datos.PrecioCentavos < 0 || datos.Stock < 0 {
			http.Error(w, "datos inválidos", http.StatusBadRequest)
			return
		}
		for i, p := range productos {
			if p.ID == id {
				datos.ID = id
				productos[i] = datos
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(datos)
				return
			}
		}
		http.Error(w, "producto no encontrado", http.StatusNotFound)
	})

	mux.HandleFunc("DELETE /productos/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.Error(w, "id inválido", http.StatusBadRequest)
			return
		}
		for i, p := range productos {
			if p.ID == id {
				productos = append(productos[:i], productos[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		http.Error(w, "producto no encontrado", http.StatusNotFound)
	})

	log.Println("Servidor escuchando en http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}
