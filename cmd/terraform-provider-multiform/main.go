package main

import (
	"context"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/ivanfitenko/terraform-provider-multiform/cmd/terraform-provider-multiform/internal/multiformprovider"
)

func main() {
	err := providerserver.Serve(context.Background(), multiformprovider.New, providerserver.ServeOpts{
		Address: "registry.terraform.io/ivanfitenko/multiform",
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
