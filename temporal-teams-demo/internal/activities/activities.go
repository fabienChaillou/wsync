package activities

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/activity"

	"example.com/temporal-teams-demo/internal/shared"
)

// Activities porte les dépendances (clients HTTP, DB...). Vide pour la démo.
type Activities struct{}

func (a *Activities) Plan(ctx context.Context, in shared.DeployInput) (string, error) {
	activity.GetLogger(ctx).Info("plan", "team", in.Team, "env", in.Env)
	time.Sleep(2 * time.Second)
	return fmt.Sprintf("plan: deploy %s on %s (team %s)", in.Version, in.Env, in.Team), nil
}

func (a *Activities) Apply(ctx context.Context, in shared.DeployInput) error {
	for i := 1; i <= 5; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		activity.GetLogger(ctx).Info("apply", "team", in.Team, "progress", i*20)
		activity.RecordHeartbeat(ctx, i)
		time.Sleep(time.Second)
	}
	return nil
}

func (a *Activities) Notify(ctx context.Context, team, msg string) error {
	activity.GetLogger(ctx).Info("notify", "team", team, "msg", msg)
	return nil
}
