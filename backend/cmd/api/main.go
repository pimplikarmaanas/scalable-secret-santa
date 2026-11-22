package main

import (
	"github.com/aws/aws-lambda-go/lambda"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/api"
)

func main() {
	lambda.Start(api.Handle)
}
