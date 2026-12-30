package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func tokenDePrueba(t *testing.T, usuarioID int64) string {
	t.Helper()
	jwtSecret = []byte("secreto-de-prueba-de-minimo-32-caracteres")
	claims := claimsJWT{
		UsuarioID: usuarioID,
		Email:     "raul@ejemplo.com",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "1",
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(jwtSecret)
	if err != nil {
		t.Fatalf("no se pudo firmar el token de prueba: %v", err)
	}
	return token
}

func TestProtegerSinToken(t *testing.T) {
	manejador := proteger(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	peticion := httptest.NewRequest(http.MethodGet, "/productos", nil)
	respuesta := httptest.NewRecorder()

	manejador(respuesta, peticion)

	if respuesta.Code != http.StatusUnauthorized {
		t.Fatalf("esperaba 401 sin token, llegó %d", respuesta.Code)
	}
}

func TestProtegerTokenInvalido(t *testing.T) {
	tokenDePrueba(t, 1)
	manejador := proteger(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	peticion := httptest.NewRequest(http.MethodGet, "/productos", nil)
	peticion.Header.Set("Authorization", "Bearer token-falso")
	respuesta := httptest.NewRecorder()

	manejador(respuesta, peticion)

	if respuesta.Code != http.StatusUnauthorized {
		t.Fatalf("esperaba 401 con token inválido, llegó %d", respuesta.Code)
	}
}

func TestProtegerTokenValido(t *testing.T) {
	token := tokenDePrueba(t, 7)
	manejador := proteger(func(w http.ResponseWriter, r *http.Request) {
		id, ok := usuarioIDDesdeContexto(r)
		if !ok || id != 7 {
			t.Fatalf("esperaba id 7 en el contexto, llegó %d (ok=%v)", id, ok)
		}
		w.WriteHeader(http.StatusOK)
	})
	peticion := httptest.NewRequest(http.MethodGet, "/productos", nil)
	peticion.Header.Set("Authorization", "Bearer "+token)
	respuesta := httptest.NewRecorder()

	manejador(respuesta, peticion)

	if respuesta.Code != http.StatusOK {
		t.Fatalf("esperaba 200 con token válido, llegó %d", respuesta.Code)
	}
}

func TestRegistrarAuditoriaEncolaEvento(t *testing.T) {
	for len(canalAuditoria) > 0 {
		<-canalAuditoria
	}

	peticion := httptest.NewRequest(http.MethodPost, "/productos", nil)
	ctx := context.WithValue(peticion.Context(), usuarioIDKey, int64(1))
	peticion = peticion.WithContext(ctx)

	registrarAuditoria(peticion, "crear", "producto", 99, "producto creado")

	select {
	case evento := <-canalAuditoria:
		if evento.Accion != "crear" || evento.Entidad != "producto" {
			t.Fatalf("evento inesperado: %+v", evento)
		}
		if evento.UsuarioID == nil || *evento.UsuarioID != 1 {
			t.Fatalf("esperaba usuario_id 1 en el evento: %+v", evento)
		}
	case <-time.After(time.Second):
		t.Fatal("el evento de auditoría no llegó al canal")
	}
}
