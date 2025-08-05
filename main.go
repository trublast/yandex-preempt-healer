package main

import (
	"crypto/rsa"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
)

const yc_url = "https://compute.api.cloud.yandex.net"

func signedToken() string {
	claims := jwt.RegisteredClaims{
		Issuer:    keyData.ServiceAccountId,
		ExpiresAt: jwt.NewNumericDate(time.Now().UTC().Add(1 * time.Hour)),
		IssuedAt:  jwt.NewNumericDate(time.Now().UTC()),
		NotBefore: jwt.NewNumericDate(time.Now().UTC()),
		Audience:  []string{"https://iam.api.cloud.yandex.net/iam/v1/tokens"},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodPS256, claims)
	token.Header["kid"] = keyData.Id

	privateKey := loadPrivateKey()
	signed, err := token.SignedString(privateKey)
	if err != nil {
		panic(err)
	}
	return signed
}

type keyFileStruct struct {
	Id               string `json:"id"`
	ServiceAccountId string `json:"service_account_id"`
	PrivateKey       string `json:"private_key"`
}

type yandexInstance struct {
	Id   string `json:"id"`
	Name string `json:"name"`
}
type yandexInstanceList struct {
	Instances []yandexInstance `json:"instances"`
}

func loadPrivateKey() *rsa.PrivateKey {

	rsaPrivateKey, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(keyData.PrivateKey))
	if err != nil {
		panic(err)
	}
	return rsaPrivateKey
}

func getIAMToken() string {
	jot := signedToken()
	resp, err := http.Post(
		"https://iam.api.cloud.yandex.net/iam/v1/tokens",
		"application/json",
		strings.NewReader(fmt.Sprintf(`{"jwt":"%s"}`, jot)),
	)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		panic(fmt.Sprintf("%s: %s", resp.Status, body))
	}
	var data struct {
		IAMToken string `json:"iamToken"`
	}
	err = json.NewDecoder(resp.Body).Decode(&data)
	if err != nil {
		panic(err)
	}
	log.Print("Token refreshed")
	return data.IAMToken
}

var (
	keyData keyFileStruct
	token   string
)

func reconsileNodes(folderID *string, nodeMatch *string, token *string) {
	log.Print("List stopped nodes")
	params := url.Values{}
	params.Add("folderId", *folderID)
	params.Add("filter", "status=\"STOPPED\"")

	req, _ := http.NewRequest(http.MethodGet, yc_url+"/compute/v1/instances?"+params.Encode(), nil)
	req.Header.Set("Authorization", "Bearer "+*token)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		panic(fmt.Sprintf("%s: %s", resp.Status, body))
	}
	var instances yandexInstanceList
	err = json.NewDecoder(resp.Body).Decode(&instances)
	if err != nil {
		panic(err)
	}
	for _, instance := range instances.Instances {
		matched, err := regexp.MatchString(*nodeMatch, instance.Name)
		if err != nil {
			log.Fatal(err)
		}
		if !matched {
			log.Printf("%s not matched pattern %s", instance.Name, *nodeMatch)
		} else {
			log.Printf("Staring instance %s %s", instance.Id, instance.Name)
			req, _ := http.NewRequest(http.MethodPost, yc_url+"/compute/v1/instances/"+instance.Id+":start", nil)
			req.Header.Set("Authorization", "Bearer "+*token)
			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				log.Fatal(err)
			}
			log.Printf("Resonse code %s", resp.Status)
			defer resp.Body.Close()
		}
	}
}

func main() {

	data, err := os.ReadFile("service-acount-json")
	if err != nil {
		panic(err)
	}

	if err := json.Unmarshal(data, &keyData); err != nil {
		panic(err)
	}

	folderID := flag.String("folder-id", "", "Your Yandex.Cloud folder id")
	nodeMatch := flag.String("node-match", "", "Node name selector. Examples: 'node-1|node-2', '^woker', '^kube-master-(1|2)'")
	flag.Parse()

	token = getIAMToken()

	ticker_token_refresh := time.NewTicker(30 * time.Minute)
	quit := make(chan struct{})
	go func() {
		for {
			select {
			case <-ticker_token_refresh.C:
				token = getIAMToken()
			case <-quit:
				ticker_token_refresh.Stop()
				return
			}
		}
	}()

	ticker_nodes := time.NewTicker(30 * time.Second)
	for {
		select {
		case <-ticker_nodes.C:
			reconsileNodes(folderID, nodeMatch, &token)
		case <-quit:
			ticker_nodes.Stop()
			return
		}
	}

}
