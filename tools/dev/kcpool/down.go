package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// wake resumes a box that paused, so its containers can be removed.
func (a *App) wake(ctx context.Context, l Lease) error {
	info, err := a.Cloud.Inspect(ctx, l.Account)
	if err != nil {
		return err
	}
	if info.Box == nil || info.Box.Name != l.Box {
		return nil // the box is gone, and so are its containers
	}
	if info.Box.CooldownUntil.After(a.Now()) {
		return fmt.Errorf("account %d: box %s is in cooldown until %s; run down again then", l.Account, l.Box, info.Box.CooldownUntil.Format(time.RFC3339))
	}
	if info.Box.State != stateRunning {
		return a.Cloud.Resume(ctx, l.Account, l.Box)
	}
	return nil
}

// teardown removes a lease's containers and forward. A failure keeps the lease.
func (a *App) teardown(ctx context.Context, l Lease, volumes bool) error {
	if l.Remote() {
		if err := a.wake(ctx, l); err != nil {
			return err
		}
	}
	files := map[string]string{kindKC: kcFile, kindObs: obsFile}
	args := composeArgs(l.Project, baseFile, files[l.Kind])
	env := kcEnv(l)
	if l.Kind == kindObs {
		env = obsEnv(l)
		args = append(args, "--profile", "operator")
	}
	args = append(args, "down")
	if volumes {
		args = append(args, "-v")
	}
	if out, err := a.Host.Machine(l.Account, l.Box).Run(ctx, Cmd{Args: args, Env: env, Timeout: 10 * time.Minute}); err != nil {
		return fmt.Errorf("%s: docker compose down: %w\n%s", l.Project, err, tail(out))
	}
	a.Fwd.Stop(l.ForwardPID, l.ForwardStart)
	return nil
}

// Down removes only the task's own containers, forward and lease. When the
// last Keycloak lease is gone it also removes the shared telemetry, and a box
// with no lease left is stopped if this tool created it.
func (a *App) Down(ctx context.Context, task string, purge bool) error {
	if !validTask(task) {
		return fmt.Errorf("kcpool: %q is not a valid task id", task)
	}
	st, err := a.Store.Load()
	if err != nil {
		return err
	}
	i, ok := st.find(task, kindKC)
	if !ok {
		a.logf("task %s has no lease: nothing to remove", task)
		return nil
	}
	kc := st.Leases[i]
	obs := Lease{Holder: holderObs, Kind: kindObs}
	if j, ok := st.find(holderObs, kindObs); ok {
		obs = st.Leases[j]
	}
	// The local stack goes first: it is the client of both.
	stack := append(composeArgs(stackProject(task), baseFile, remoteFile), "down")
	if purge {
		stack = append(stack, "-v")
	}
	if _, err := a.Host.Machine(0, "").Run(ctx, Cmd{Args: stack, Env: stackEnv(task, kc, obs), Timeout: 10 * time.Minute, Stream: a.Out}); err != nil {
		return fmt.Errorf("stopping the local stack %s: %w", stackProject(task), err)
	}
	if err := a.teardown(ctx, kc, true); err != nil {
		return err
	}
	last := false
	err = a.Store.Update(ctx, func(st *State) error {
		st.remove(task, kindKC)
		last = !st.hasKind(kindKC)
		return nil
	})
	if err != nil {
		return err
	}
	if last && obs.Project != "" {
		if err := a.teardown(ctx, obs, false); err != nil {
			return err
		}
		if err := a.Store.Update(ctx, func(st *State) error { st.remove(holderObs, kindObs); return nil }); err != nil {
			return err
		}
	}
	return a.stopIdleBoxes(ctx, kc.Account, obs.Account)
}

func (st State) hasKind(kind string) bool {
	for _, l := range st.Leases {
		if l.Kind == kind {
			return true
		}
	}
	return false
}

// stopIdleBoxes stops the boxes of the accounts a down just freed (the task's
// and the telemetry's) when they have no lease left and this tool created
// them. A box found already present is never stopped by this tool.
func (a *App) stopIdleBoxes(ctx context.Context, accounts ...int) error {
	return a.Store.Update(ctx, func(st *State) error {
		for key, rec := range st.Boxes {
			account, err := strconv.Atoi(key)
			if err != nil || !rec.Created || !slices.Contains(accounts, account) || st.onAccount(account, kindKC)+st.onAccount(account, kindObs) > 0 {
				continue
			}
			a.logf("account %d: no lease left, stopping box %s", account, rec.Name)
			if err := a.Cloud.Stop(ctx, account, rec.Name); err != nil {
				return err
			}
		}
		return nil
	})
}
