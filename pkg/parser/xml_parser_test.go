package parser

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/burnettdev/bods2otel/pkg/bods"
)

const siri = `<Siri><ServiceDelivery><VehicleMonitoringDelivery>
<VehicleActivity><RecordedAtTime>2026-07-01T12:00:00+00:00</RecordedAtTime><MonitoredVehicleJourney>
<LineRef>49x</LineRef><VehicleRef>BUS1</VehicleRef><OriginName>Lyde_Green__Science_Park</OriginName>
<VehicleLocation><Longitude>0.000000</Longitude><Latitude>51.47</Latitude></VehicleLocation></MonitoredVehicleJourney></VehicleActivity>
<VehicleActivity><MonitoredVehicleJourney><VehicleRef>BUS2</VehicleRef></MonitoredVehicleJourney></VehicleActivity>
<VehicleActivity><MonitoredVehicleJourney><VehicleRef>BUS3</VehicleRef>
<VehicleLocation><Longitude>NaN</Longitude><Latitude>bad</Latitude></VehicleLocation></MonitoredVehicleJourney></VehicleActivity>
</VehicleMonitoringDelivery></ServiceDelivery></Siri>`

func TestParseBusData(t *testing.T) {
	// 13:00 BST is 12:00 UTC; the timestamp is labelled Z, so it must be UTC.
	at := time.Date(2026, 7, 1, 13, 0, 0, 0, time.FixedZone("BST", 3600))
	d, err := NewXMLParser().ParseBusData(context.Background(), &bods.BusData{XMLData: siri, LineRef: "49x", Timestamp: at})
	if err != nil {
		t.Fatal(err)
	}
	if d.Timestamp != "2026-07-01T12:00:00.000Z" {
		t.Errorf("timestamp = %s", d.Timestamp)
	}
	v := d.VehicleData
	if len(v) != 3 {
		t.Fatalf("got %d vehicles, want 3", len(v))
	}
	if v[0].OriginName != "Lyde Green - Science Park" || v[0].Longitude == nil || *v[0].Longitude != 0 || v[0].Latitude == nil || *v[0].Latitude != 51.47 {
		t.Errorf("vehicle 0 = %+v", v[0])
	}
	for _, x := range v[1:] {
		if x.Longitude != nil || x.Latitude != nil {
			t.Errorf("%s: invalid or missing location should be nil", x.VehicleRef)
		}
		b, err := json.Marshal(x)
		if err != nil || strings.Contains(string(b), "itude") {
			t.Errorf("%s: json = %s, err = %v", x.VehicleRef, b, err)
		}
	}
}

func TestParseSingleAndEmpty(t *testing.T) {
	for xml, want := range map[string]int{
		`<Siri><ServiceDelivery><VehicleMonitoringDelivery><VehicleActivity><ValidUntilTime>x</ValidUntilTime></VehicleActivity></VehicleMonitoringDelivery></ServiceDelivery></Siri>`: 1,
		`<Siri><ServiceDelivery><VehicleMonitoringDelivery/></ServiceDelivery></Siri>`:                                                                                                 0,
	} {
		d, err := NewXMLParser().ParseBusData(context.Background(), &bods.BusData{XMLData: xml})
		if err != nil || len(d.VehicleData) != want {
			t.Errorf("err = %v, data = %+v, want %d vehicles", err, d, want)
		}
	}
}
