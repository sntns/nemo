package drivertest_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
)

func TestFakeDriver(t *testing.T) {
	drivertest.TestDriver(t, drivertest.Harness{
		Open: func(*testing.T) driver.Driver {
			return drivertest.NewFakeDriver()
		},
		SucceedImage: drivertest.SucceedImage,
		FailImage:    drivertest.FailImage,
		SleepImage:   drivertest.SleepImage,
		MissingImage: drivertest.MissingImage,
	})
}
