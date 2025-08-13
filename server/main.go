// server/main.go
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
	"github.com/hyperledger/fabric-sdk-go/pkg/core/config"
	"github.com/hyperledger/fabric-sdk-go/pkg/gateway"
	"github.com/spf13/viper"
)

// ===============================================================
// ĐỊNH NGHĨA CÁC STRUCT DỮ LIỆU
// ===============================================================

// Struct để nhận request invoke từ client
type InvokeRequest struct {
	Function string   `json:"function"`
	Args     []string `json:"args"`
}

// Struct để mô tả tài sản, khớp với chaincode
type Asset struct {
	ID    string `json:"assetID"`
	Owner string `json:"owner"`
}

// ===============================================================

func main() {
	// --- 1. Tải cấu hình từ file config.yaml ---
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath("./config")
	if err := viper.ReadInConfig(); err != nil {
		panic(fmt.Errorf("fatal error config file: %w", err))
	}

	// --- 2. Thiết lập kết nối đến Fabric Gateway ---
	os.Setenv("DISCOVERY_AS_LOCALHOST", "true")
	wallet, err := gateway.NewFileSystemWallet("wallet")
	if err != nil {
		panic(fmt.Sprintf("Failed to create wallet: %s\n", err))
	}

	ccpPath := viper.GetString("connectionProfile")
	userName := viper.GetString("userName")

	if !wallet.Exists(userName) {
		err = populateWallet(wallet)
		if err != nil {
			panic(fmt.Sprintf("Failed to populate wallet contents: %s\n", err))
		}
	}

	gw, err := gateway.Connect(
		gateway.WithConfig(config.FromFile(filepath.Clean(ccpPath))),
		gateway.WithIdentity(wallet, userName),
	)
	if err != nil {
		panic(fmt.Sprintf("Failed to connect to gateway: %s\n", err))
	}
	defer gw.Close()

	network, err := gw.GetNetwork(viper.GetString("channelName"))
	if err != nil {
		panic(fmt.Sprintf("Failed to get network: %s\n", err))
	}
	contract := network.GetContract(viper.GetString("chaincodeName"))

	// --- 3. Khởi tạo Gin Web Server ---
	router := gin.Default()

	// --- 4. Định nghĩa các API Endpoint ---

	// Endpoint để query (đọc dữ liệu)
	router.GET("/assets/:id", func(c *gin.Context) {
		assetID := c.Param("id")
		fmt.Printf("--> Evaluating transaction: ReadAsset, ID: %s\n", assetID)

		result, err := contract.EvaluateTransaction("ReadAsset", assetID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": fmt.Sprintf("Asset %s not found. Details: %s", assetID, err.Error())})
			return
		}

		var asset Asset
		json.Unmarshal(result, &asset)
		c.JSON(http.StatusOK, asset)
	})

	// Endpoint để invoke (ghi dữ liệu)
	router.POST("/assets", func(c *gin.Context) {
		var req InvokeRequest // Dòng này cần định nghĩa của struct InvokeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		fmt.Printf("--> Submitting transaction: %s, Args: %v\n", req.Function, req.Args)

		var argsForTx []string
		argsForTx = append(argsForTx, req.Args...)

		result, err := contract.SubmitTransaction(req.Function, argsForTx...)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("Failed to submit transaction: %s", err)})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"payload": string(result)})
	})

	// --- 5. Chạy Server ---
	fmt.Println("--- API Server is running on port 8080 ---")
	router.Run(":8080")
}

// Hàm populateWallet
func populateWallet(wallet *gateway.Wallet) error {
	userName := viper.GetString("userName")
	orgName := viper.GetString("orgName")

	certPath := viper.GetString("userCertPath")
	keyDir := viper.GetString("userKeyDir")

	if certPath == "" || keyDir == "" {
		return fmt.Errorf("userCertPath or userKeyDir not found in config.yaml")
	}

	cert, err := os.ReadFile(filepath.Clean(certPath))
	if err != nil {
		return err
	}

	keyPath, err := findPrivateKey(keyDir)
	if err != nil {
		return err
	}
	key, err := os.ReadFile(filepath.Clean(keyPath))
	if err != nil {
		return err
	}

	identity := gateway.NewX509Identity(orgName+"MSP", string(cert), string(key))

	return wallet.Put(userName, identity)
}

// Hàm tiện ích để tìm file private key
func findPrivateKey(dir string) (string, error) {
	keyPath := ""
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			keyPath = path
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if keyPath == "" {
		return "", fmt.Errorf("no private key found in directory %s", dir)
	}
	return keyPath, nil
}