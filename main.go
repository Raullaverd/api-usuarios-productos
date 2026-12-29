package main

import (
	"encoding/json"
	"log"
	"net/http"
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
	log.Println("Servidor escuchando en http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}
