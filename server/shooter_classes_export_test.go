package main

import (
	"strings"
	"testing"
)

func TestShooterClassesCSV(t *testing.T) {
	i := func(n int) *int { return &n }
	data := shooterClassesCSV([]ShooterClass{
		{Code: "13", Name: "Schützenklasse männlich", ShortName: "SK m", MinAge: i(21), MaxAge: i(40), Type: i(0), Sex: i(1)},
		{Code: "50", Name: "Auflage; offen", Type: i(2)},
	})
	want := "KLASSENNR;KLASSE;KlasseKURZ;ALTERVON;ALTERBIS;TYP;KLASSENTYP\r\n" +
		"13;Sch\xfctzenklasse m\xe4nnlich;SK m;21;40;0;1\r\n" +
		"50;Auflage, offen;;;;2;\r\n"
	if string(data) != want {
		t.Fatalf("CSV:\n%q\nerwartet\n%q", data, want)
	}
	if strings.Count(string(data), "\r\n") != 3 {
		t.Fatal("Zeilenenden")
	}
}
