package app

import (
	"errors"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

func operationRefusal(err error) error {
	if busy, ok := errors.AsType[*staffing.OperationBusy](err); ok {
		return refuse("conflict", i18n.Errorf("apply.refused_busy", busy.Instance))
	}
	return err
}
