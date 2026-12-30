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

	"os"

	"golang.org/x/crypto/bcrypt"

	"context"

	"github.com/golang-jwt/jwt/v5"

	"os/signal"
	"sync"
	"syscall"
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

type claimsJWT struct {
	UsuarioID int64  `json:"uid"`
	Email     string `json:"email"`
	jwt.RegisteredClaims
}

var db *sql.DB
var jwtSecret []byte

type claveContexto string

const usuarioIDKey claveContexto = "usuario_id"

func main() {

	secreto := os.Getenv("JWT_SECRET")
	if len(secreto) < 32 {
		log.Fatal("falta JWT_SECRET de mínimo 32 caracteres")
	}
	jwtSecret = []byte(secreto)

	dbHost := os.Getenv("DB_HOST")
	if dbHost == "" {
		dbHost = "127.0.0.1"
	}
	dbPuerto := os.Getenv("DB_PORT")
	if dbPuerto == "" {
		dbPuerto = "3306"
	}
	dbNombre := os.Getenv("DB_NAME")
	if dbNombre == "" {
		dbNombre = "api_db"
	}
	dbUsuario := os.Getenv("DB_USER")
	dbClave := os.Getenv("DB_PASSWORD")
	if dbUsuario == "" || dbClave == "" {
		log.Fatal("faltan DB_USER o DB_PASSWORD en el entorno")
	}
	dsn := dbUsuario + ":" + dbClave + "@tcp(" + dbHost + ":" + dbPuerto + ")/" + dbNombre + "?parseTime=true"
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
	iniciarAuditoria()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/registro", registrarUsuario)
	mux.HandleFunc("POST /auth/login", iniciarSesion)
	mux.HandleFunc("GET /usuarios", proteger(listarUsuarios))
	mux.HandleFunc("GET /usuarios/{id}", proteger(obtenerUsuario))
	mux.HandleFunc("PUT /usuarios/{id}", proteger(actualizarUsuario))
	mux.HandleFunc("DELETE /usuarios/{id}", proteger(eliminarUsuario))
	mux.HandleFunc("GET /productos", proteger(func(w http.ResponseWriter, r *http.Request) {
		pagina := 1
		limite := 20

		if valor := r.URL.Query().Get("pagina"); valor != "" {
			numero, err := strconv.Atoi(valor)
			if err != nil || numero < 1 {
				http.Error(w, "pagina inválida", http.StatusBadRequest)
				return
			}
			pagina = numero
		}

		if valor := r.URL.Query().Get("limite"); valor != "" {
			numero, err := strconv.Atoi(valor)
			if err != nil || numero < 1 || numero > 100 {
				http.Error(w, "limite inválido", http.StatusBadRequest)
				return
			}
			limite = numero
		}

		busqueda := strings.TrimSpace(r.URL.Query().Get("buscar"))
		patron := "%" + busqueda + "%"
		var total int
		if err := db.QueryRow(
			"SELECT COUNT(*) FROM productos WHERE nombre LIKE ? OR sku LIKE ?",
			patron, patron,
		).Scan(&total); err != nil {
			log.Println("error contando productos:", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}

		desplazamiento := (pagina - 1) * limite
		rows, err := db.Query(
			"SELECT id, sku, nombre, precio_centavos, stock FROM productos WHERE nombre LIKE ? OR sku LIKE ? ORDER BY id LIMIT ? OFFSET ?",
			patron, patron, limite, desplazamiento,
		)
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

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(map[string]any{
			"datos":  productos,
			"pagina": pagina,
			"limite": limite,
			"total":  total,
		})
	}))

	mux.HandleFunc("POST /productos", proteger(func(w http.ResponseWriter, r *http.Request) {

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
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(nuevo)
		registrarAuditoria(r, "crear", "producto", nuevo.ID, "producto creado")

	}))

	mux.HandleFunc("GET /productos/{id}", proteger(func(w http.ResponseWriter, r *http.Request) {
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
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(p)
	}))

	mux.HandleFunc("PUT /productos/{id}", proteger(func(w http.ResponseWriter, r *http.Request) {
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
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(datos)
		registrarAuditoria(r, "actualizar", "producto", id, "producto actualizado")
	}))

	mux.HandleFunc("DELETE /productos/{id}", proteger(func(w http.ResponseWriter, r *http.Request) {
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
		registrarAuditoria(r, "eliminar", "producto", id, "producto eliminado")
	}))
	servidor := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, detener := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer detener()

	go func() {
		<-ctx.Done()
		log.Println("apagando servidor...")
		ctxApagado, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelar()
		if err := servidor.Shutdown(ctxApagado); err != nil {
			log.Println("error apagando servidor:", err)
		}
	}()

	log.Println("Servidor escuchando en http://localhost:8080")
	if err := servidor.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}

	close(canalAuditoria)
	auditoriaWG.Wait()
	log.Println("servidor apagado")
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
	r = r.WithContext(context.WithValue(r.Context(), usuarioIDKey, id))
	registrarAuditoria(r, "crear", "usuario", id, "usuario registrado")
	json.NewEncoder(w).Encode(Usuario{
		ID:     id,
		Nombre: req.Nombre,
		Email:  req.Email,
	})
}

func iniciarSesion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" || req.Password == "" {
		http.Error(w, "correo y contraseña son obligatorios", http.StatusBadRequest)
		return
	}

	var usuario Usuario
	var hash string
	err := db.QueryRow(
		"SELECT id, nombre, email, password_hash FROM usuarios WHERE email = ?",
		req.Email,
	).Scan(&usuario.ID, &usuario.Nombre, &usuario.Email, &hash)
	if err == sql.ErrNoRows {
		http.Error(w, "correo o contraseña incorrectos", http.StatusUnauthorized)
		return
	}
	if err != nil {
		log.Println("error buscando usuario:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)); err != nil {
		http.Error(w, "correo o contraseña incorrectos", http.StatusUnauthorized)
		return
	}

	ahora := time.Now()
	claims := claimsJWT{
		UsuarioID: usuario.ID,
		Email:     usuario.Email,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(usuario.ID, 10),
			IssuedAt:  jwt.NewNumericDate(ahora),
			ExpiresAt: jwt.NewNumericDate(ahora.Add(time.Hour)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenFirmado, err := token.SignedString(jwtSecret)
	if err != nil {
		log.Println("error firmando token:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), usuarioIDKey, usuario.ID))
	registrarAuditoria(r, "login", "usuario", usuario.ID, "inicio de sesión")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{
		"token":             tokenFirmado,
		"tipo":              "Bearer",
		"vence_en_segundos": 3600,
		"usuario":           usuario,
	})
}
func proteger(siguiente http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		encabezado := r.Header.Get("Authorization")
		tokenTexto, ok := strings.CutPrefix(encabezado, "Bearer ")
		if !ok || strings.TrimSpace(tokenTexto) == "" {
			http.Error(w, "token requerido", http.StatusUnauthorized)
			return
		}

		claims := &claimsJWT{}
		token, err := jwt.ParseWithClaims(tokenTexto, claims, func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, errors.New("método de firma no permitido")
			}
			return jwtSecret, nil
		}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
		if err != nil || !token.Valid {
			http.Error(w, "token inválido o vencido", http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), usuarioIDKey, claims.UsuarioID)
		siguiente(w, r.WithContext(ctx))
	}
}

func usuarioIDDesdeContexto(r *http.Request) (int64, bool) {
	id, ok := r.Context().Value(usuarioIDKey).(int64)
	return id, ok
}

func listarUsuarios(w http.ResponseWriter, r *http.Request) {
	pagina := 1
	limite := 20

	if valor := r.URL.Query().Get("pagina"); valor != "" {
		numero, err := strconv.Atoi(valor)
		if err != nil || numero < 1 {
			http.Error(w, "pagina inválida", http.StatusBadRequest)
			return
		}
		pagina = numero
	}

	if valor := r.URL.Query().Get("limite"); valor != "" {
		numero, err := strconv.Atoi(valor)
		if err != nil || numero < 1 || numero > 100 {
			http.Error(w, "limite inválido", http.StatusBadRequest)
			return
		}
		limite = numero
	}

	var total int
	if err := db.QueryRow("SELECT COUNT(*) FROM usuarios").Scan(&total); err != nil {
		log.Println("error contando usuarios:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	desplazamiento := (pagina - 1) * limite
	rows, err := db.Query(
		"SELECT id, nombre, email FROM usuarios ORDER BY id LIMIT ? OFFSET ?",
		limite, desplazamiento,
	)
	if err != nil {
		log.Println("error listando usuarios:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	usuarios := []Usuario{}
	for rows.Next() {
		var u Usuario
		if err := rows.Scan(&u.ID, &u.Nombre, &u.Email); err != nil {
			log.Println("error leyendo usuario:", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		usuarios = append(usuarios, u)
	}
	if err := rows.Err(); err != nil {
		log.Println("error recorriendo usuarios:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{
		"datos":  usuarios,
		"pagina": pagina,
		"limite": limite,
		"total":  total,
	})
}

func obtenerUsuario(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "id inválido", http.StatusBadRequest)
		return
	}

	var u Usuario
	err = db.QueryRow(
		"SELECT id, nombre, email FROM usuarios WHERE id = ?",
		id,
	).Scan(&u.ID, &u.Nombre, &u.Email)
	if err == sql.ErrNoRows {
		http.Error(w, "usuario no encontrado", http.StatusNotFound)
		return
	}
	if err != nil {
		log.Println("error buscando usuario:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(u)
}

func actualizarUsuario(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "id inválido", http.StatusBadRequest)
		return
	}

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
	if req.Nombre == "" || !strings.Contains(req.Email, "@") {
		http.Error(w, "nombre y correo válido son obligatorios", http.StatusBadRequest)
		return
	}
	if req.Password != "" && len(req.Password) < 8 {
		http.Error(w, "la contraseña debe tener mínimo 8 caracteres", http.StatusBadRequest)
		return
	}

	var existe int64
	err = db.QueryRow("SELECT id FROM usuarios WHERE id = ?", id).Scan(&existe)
	if err == sql.ErrNoRows {
		http.Error(w, "usuario no encontrado", http.StatusNotFound)
		return
	}
	if err != nil {
		log.Println("error buscando usuario:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	if req.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			log.Println("error generando huella:", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
			return
		}
		_, err = db.Exec(
			"UPDATE usuarios SET nombre = ?, email = ?, password_hash = ? WHERE id = ?",
			req.Nombre, req.Email, string(hash), id,
		)
	} else {
		_, err = db.Exec(
			"UPDATE usuarios SET nombre = ?, email = ? WHERE id = ?",
			req.Nombre, req.Email, id,
		)
	}
	if err != nil {
		if strings.Contains(err.Error(), "1062") {
			http.Error(w, "el correo ya está registrado", http.StatusConflict)
			return
		}
		log.Println("error actualizando usuario:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(Usuario{ID: id, Nombre: req.Nombre, Email: req.Email})
	registrarAuditoria(r, "actualizar", "usuario", id, "usuario actualizado")
}

func eliminarUsuario(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "id inválido", http.StatusBadRequest)
		return
	}

	propioID, ok := usuarioIDDesdeContexto(r)
	if ok && propioID == id {
		http.Error(w, "no puedes borrar tu propio usuario", http.StatusBadRequest)
		return
	}

	resultado, err := db.Exec("DELETE FROM usuarios WHERE id = ?", id)
	if err != nil {
		log.Println("error borrando usuario:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	filas, err := resultado.RowsAffected()
	if err != nil {
		log.Println("error verificando borrado:", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}
	if filas == 0 {
		http.Error(w, "usuario no encontrado", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
	registrarAuditoria(r, "eliminar", "usuario", id, "usuario eliminado")
}

type eventoAuditoria struct {
	UsuarioID *int64
	Accion    string
	Entidad   string
	EntidadID *int64
	Detalle   string
}

var canalAuditoria = make(chan eventoAuditoria, 100)
var auditoriaWG sync.WaitGroup

func iniciarAuditoria() {
	for i := 0; i < 3; i++ {
		auditoriaWG.Add(1)
		go trabajadorAuditoria(i + 1)
	}
}

func trabajadorAuditoria(numero int) {
	defer auditoriaWG.Done()
	for evento := range canalAuditoria {
		_, err := db.Exec(
			"INSERT INTO audit_logs (usuario_id, accion, entidad, entidad_id, detalle) VALUES (?, ?, ?, ?, ?)",
			evento.UsuarioID, evento.Accion, evento.Entidad, evento.EntidadID, evento.Detalle,
		)
		if err != nil {
			log.Printf("trabajador de auditoría %d: error guardando evento: %v", numero, err)
		}
	}
}

func registrarAuditoria(r *http.Request, accion string, entidad string, entidadID int64, detalle string) {
	var usuarioID *int64
	if id, ok := usuarioIDDesdeContexto(r); ok {
		usuarioID = &id
	}

	var entidadIDPtr *int64
	if entidadID > 0 {
		entidadIDPtr = &entidadID
	}

	evento := eventoAuditoria{
		UsuarioID: usuarioID,
		Accion:    accion,
		Entidad:   entidad,
		EntidadID: entidadIDPtr,
		Detalle:   detalle,
	}

	select {
	case canalAuditoria <- evento:
	default:
		log.Println("canal de auditoría lleno, evento no registrado:", accion, entidad, entidadID)
	}
}
