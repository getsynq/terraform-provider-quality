package acctest

import (
	"context"
	"fmt"
	"os"

	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	commonv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
)

// CheckSelectsAssets checks with the real API that the ResolverQL text in the
// attribute of the data source compiles and selects at least one asset. It
// reads the credentials from the environment, as AccFactories does.
func CheckSelectsAssets(name, attr string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(name, attr, func(text string) error {
		ctx := context.Background()
		c, err := client.New(ctx, client.Config{
			ClientID:     os.Getenv("QUALITY_CLIENT_ID"),
			ClientSecret: os.Getenv("QUALITY_CLIENT_SECRET"),
			Endpoint:     os.Getenv("QUALITY_API_ENDPOINT"),
			Region:       os.Getenv("QUALITY_REGION"),
		})
		if err != nil {
			return err
		}
		defer func() { _ = c.Close() }()
		resp, err := c.Queries().ResolveQuery(ctx, &queriesv1.ResolveQueryRequest{
			Selection:  &queriesv1.ResolveQueryRequest_ResolverQl{ResolverQl: text},
			Pagination: &commonv1.Pagination{PageSize: proto.Int32(1)},
		})
		if err != nil {
			return fmt.Errorf("resolve %q: %w", text, err)
		}
		if len(resp.GetEntityIds()) == 0 {
			return fmt.Errorf("%q selects no asset", text)
		}
		return nil
	})
}
