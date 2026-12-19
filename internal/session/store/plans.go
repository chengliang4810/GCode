package store

import (
	"errors"
	"os"

	"gcode/internal/contracts"
	"gcode/internal/session/plan"
	"gcode/internal/storage"
)

func (r *Repository) openPlanFolder(session contracts.Session, create bool) (*os.Root, error) {
	dir, err := r.OpenDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if create {
		if err := dir.Mkdir("plans", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return storage.OpenRealDirectory(dir, "plans")
}

func (r *Repository) SavePlan(session contracts.Session, markdown string) (contracts.PlanDocument, error) {
	folder, err := r.openPlanFolder(session, true)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	defer folder.Close()
	return plan.Save(folder, session, markdown)
}

func (r *Repository) ReadPlan(session contracts.Session, id string) (contracts.PlanDocument, error) {
	if id == "" || session.PlanID != id {
		return contracts.PlanDocument{}, contracts.ErrPlanChanged
	}
	folder, err := r.openPlanFolder(session, false)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	defer folder.Close()
	return plan.Read(folder, session)
}

func (r *Repository) removePlans(session contracts.Session) error {
	root, err := r.OpenDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return err
	}
	defer root.Close()
	plans, err := storage.OpenRealDirectory(root, "plans")
	if err != nil {
		return err
	}
	err = errors.Join(plan.RemoveSaved(plans), plans.Close())
	if err != nil {
		return err
	}
	_ = root.Remove("plans")
	return nil
}
