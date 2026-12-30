package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"

	"strings"

	"golang.org/x/crypto/bcrypt"
)

type Producto struct {
	ID             int64  `json:"id"`
	SKU            string `json:"sku"`
	Nombre         string `json:"nombre"`
	PrecioCentavos int64  `json:"precio_centavos"`
	Stock          int    `json:"stock"`
}

type Usuario struct {
	ID     int64  `json:"id"`
	Nombre string `json:"nombre"`
	Email  string `json:"email"`
}

var db *sql.DB

func main() {

	dsn := "api_user:api_pass@tcp(127.0.0.1:3306)/api_db?parseTime=true"
	var err error
	db, err = sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal("error preparando conexión a MySQL: ", err)
	}
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		log.Fatal("no se pudo conectar a MySQL: ", err)
	}
	log.Println("Conectado a MySQL")

	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/registro", registrarUsuario)
	mux.HandleFunc("GET /productos", func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.Query("SELECT id, sku, nombre, precio_centavos, stock FROM productos ORDER BY id")
		if err != nil {
			log.Println("error listando productos: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		productos := []Producto{}
		for rows.Next() {
			var p Producto
			if err := rows.Scan(&p.ID, &p.SKU, &p.Nombre, &p.PrecioCentavos, &p.Stock); err != nil {
				log.Println("error leyendo producto: ", err)
				http.Error(w, "error interno", http.StatusInternalServerError)
				return
			}
			productos = append(productos, p)
		}
		if err := rows.Err(); err != nil {
			log.Println("error recorriendo productos: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}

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
		result, err := db.Exec(
			"INSERT INTO productos (sku, nombre, precio_centavos, stock) VALUES (?, ?, ?, ?)",
			nuevo.SKU, nuevo.Nombre, nuevo.PrecioCentavos, nuevo.Stock,
		)
		if err != nil {
			var mysqlErr *mysql.MySQLError
			if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
				http.Error(w, "ya existe un producto con ese SKU", http.StatusConflict)
				return
			}
			log.Println("error creando producto: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		id, err := result.LastInsertId()
		if err != nil {
			log.Println("error obteniendo id: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		nuevo.ID = id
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
		var p Producto
		err = db.QueryRow(
			"SELECT id, sku, nombre, precio_centavos, stock FROM productos WHERE id = ?",
			id,
		).Scan(&p.ID, &p.SKU, &p.Nombre, &p.PrecioCentavos, &p.Stock)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "producto no encontrado", http.StatusNotFound)
			return
		}
		if err != nil {
			log.Println("error buscando producto: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p)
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
		result, err := db.Exec(
			"UPDATE productos SET sku = ?, nombre = ?, precio_centavos = ?, stock = ? WHERE id = ?",
			datos.SKU, datos.Nombre, datos.PrecioCentavos, datos.Stock, id,
		)
		if err != nil {
			var mysqlErr *mysql.MySQLError
			if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
				http.Error(w, "ya existe un producto con ese SKU", http.StatusConflict)
				return
			}
			log.Println("error actualizando producto: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		filas, err := result.RowsAffected()
		if err != nil {
			log.Println("error verificando actualización: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		if filas == 0 {
			http.Error(w, "producto no encontrado", http.StatusNotFound)
			return
		}
		datos.ID = id
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(datos)
	})

	mux.HandleFunc("DELETE /productos/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.Error(w, "id inválido", http.StatusBadRequest)
			return
		}
		result, err := db.Exec("DELETE FROM productos WHERE id = ?", id)
		if err != nil {
			log.Println("error borrando producto: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		filas, err := result.RowsAffected()
		if err != nil {
			log.Println("error verificando borrado: ", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		if filas == 0 {
			http.Error(w, "producto no encontrado", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	log.Println("Servidor escuchando en http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

func registrarUsuario(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Nombre   string `json:"nombre"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	req.Nombre = strings.TrimSpace(req.Nombre)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))

	if req.Nombre == "" || !strings.Contains(req.Email, "@") || len(req.Password) < 8 {
		http.Error(w, "nombre, correo válido y contraseña de mínimo 8 caracteres son obligatorios", http.StatusBadRequest)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		log.Println("error cifrando contraseña:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	resultado, err := db.Exec(
		"INSERT INTO usuarios (nombre, email, password_hash) VALUES (?, ?, ?)",
		req.Nombre, req.Email, string(hash),
	)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			http.Error(w, "el correo ya está registrado", http.StatusConflict)
			return
		}
		log.Println("error registrando usuario:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	id, err := resultado.LastInsertId()
	if err != nil {
		log.Println("error obteniendo id de usuario:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(Usuario{
		ID:     id,
		Nombre: req.Nombre,
		Email:  req.Email,
	})
}
