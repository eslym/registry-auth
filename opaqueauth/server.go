package opaqueauth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/bytemare/opaque"
)

type Server struct {
	config *opaque.Configuration
	server *opaque.Server
}

type LoginStart struct {
	LoginResponse    string
	ServerLoginState string
}

type loginState struct {
	ClientMAC  string `json:"client_mac"`
	SessionKey string `json:"session_key"`
}

func CreateSetup() (string, error) {
	conf := opaque.DefaultConfiguration()
	private, publicKey := conf.KeyGen()
	publicKeyBytes := publicKey.Encode()
	material := &opaque.ServerKeyMaterial{
		PrivateKey:     private,
		PublicKeyBytes: publicKeyBytes,
		OPRFGlobalSeed: conf.GenerateOPRFSeed(),
		Identity:       publicKeyBytes,
	}
	defer material.Flush()
	encoded := material.Encode()
	defer clear(encoded)

	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func NewServer(setup string) (*Server, error) {
	if setup == "" {
		return nil, errors.New("OPAQUE server setup is empty")
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(setup)
	if err != nil {
		return nil, errors.New("OPAQUE server setup is malformed")
	}
	defer clear(data)

	conf := opaque.DefaultConfiguration()
	material, err := conf.DecodeServerKeyMaterial(data)
	if err != nil {
		return nil, errors.New("OPAQUE server setup is malformed")
	}
	server, err := conf.Server()
	if err != nil {
		return nil, errors.New("OPAQUE server setup is invalid")
	}
	if err := server.SetKeyMaterial(material); err != nil {
		return nil, errors.New("OPAQUE server setup is malformed")
	}

	return &Server{config: conf, server: server}, nil
}

func (s *Server) GetPublicKey() string {
	return base64.RawURLEncoding.EncodeToString(s.server.ServerKeyMaterial.PublicKeyBytes)
}

func (s *Server) CreateRegistrationResponse(userIdentifier, registrationRequest string) (string, error) {
	requestData, err := decode(registrationRequest)
	if err != nil {
		return "", errors.New("OPAQUE registration request is malformed")
	}
	defer clear(requestData)
	request, err := s.server.Deserialize.RegistrationRequest(requestData)
	if err != nil {
		return "", errors.New("OPAQUE registration request is malformed")
	}
	response, err := s.server.RegistrationResponse(request, []byte(userIdentifier), nil)
	if err != nil {
		return "", errors.New("OPAQUE registration request is invalid")
	}
	return base64.RawURLEncoding.EncodeToString(response.Serialize()), nil
}

func (s *Server) ValidateRegistrationRecord(registrationRecord string) error {
	data, err := decode(registrationRecord)
	if err != nil {
		return errors.New("OPAQUE registration record is malformed")
	}
	defer clear(data)
	if _, err := s.server.Deserialize.RegistrationRecord(data); err != nil {
		return errors.New("OPAQUE registration record is malformed")
	}
	return nil
}

func (s *Server) StartLogin(userIdentifier string, registrationRecord *string, startLoginRequest string) (LoginStart, error) {
	requestData, err := decode(startLoginRequest)
	if err != nil {
		return LoginStart{}, errors.New("OPAQUE login request is malformed")
	}
	defer clear(requestData)
	request, err := s.server.Deserialize.KE1(requestData)
	if err != nil {
		return LoginStart{}, errors.New("OPAQUE login request is malformed")
	}

	var record *opaque.ClientRecord
	if registrationRecord == nil {
		record, err = s.config.GetFakeRecord([]byte("unknown:" + strings.ToLower(userIdentifier)))
	} else {
		recordData, decodeErr := decode(*registrationRecord)
		if decodeErr != nil {
			return LoginStart{}, errors.New("OPAQUE registration record is malformed")
		}
		defer clear(recordData)
		parsed, parseErr := s.server.Deserialize.RegistrationRecord(recordData)
		if parseErr != nil {
			return LoginStart{}, errors.New("OPAQUE registration record is malformed")
		}
		record = &opaque.ClientRecord{RegistrationRecord: parsed, CredentialIdentifier: []byte(userIdentifier)}
	}
	if err != nil {
		return LoginStart{}, errors.New("OPAQUE login unavailable")
	}
	response, output, err := s.server.GenerateKE2(request, record)
	if err != nil {
		return LoginStart{}, errors.New("OPAQUE login request is invalid")
	}
	stateData, err := json.Marshal(loginState{
		ClientMAC:  base64.RawURLEncoding.EncodeToString(output.ClientMAC),
		SessionKey: base64.RawURLEncoding.EncodeToString(output.SessionSecret),
	})
	clear(output.ClientMAC)
	clear(output.SessionSecret)
	if err != nil {
		return LoginStart{}, errors.New("OPAQUE login unavailable")
	}
	return LoginStart{
		LoginResponse:    base64.RawURLEncoding.EncodeToString(response.Serialize()),
		ServerLoginState: base64.RawURLEncoding.EncodeToString(stateData),
	}, nil
}

func (s *Server) FinishLogin(serverLoginState, finishLoginRequest string) (string, error) {
	stateData, err := decode(serverLoginState)
	if err != nil {
		return "", errors.New("OPAQUE login state is malformed")
	}
	defer clear(stateData)
	var state loginState
	if err := json.Unmarshal(stateData, &state); err != nil {
		return "", errors.New("OPAQUE login state is malformed")
	}
	clientMAC, err := decode(state.ClientMAC)
	if err != nil {
		return "", errors.New("OPAQUE login state is malformed")
	}
	defer clear(clientMAC)
	sessionKey, err := decode(state.SessionKey)
	if err != nil {
		return "", errors.New("OPAQUE login state is malformed")
	}
	defer clear(sessionKey)
	requestData, err := decode(finishLoginRequest)
	if err != nil {
		return "", errors.New("OPAQUE login request is malformed")
	}
	defer clear(requestData)
	request, err := s.server.Deserialize.KE3(requestData)
	if err != nil || s.server.LoginFinish(request, clientMAC) != nil {
		return "", errors.New("OPAQUE login failed")
	}

	return base64.RawURLEncoding.EncodeToString(sessionKey), nil
}

func decode(value string) ([]byte, error) {
	if value == "" || len(value) > 8192 {
		return nil, errors.New("invalid encoded OPAQUE value")
	}
	return base64.RawURLEncoding.Strict().DecodeString(value)
}
