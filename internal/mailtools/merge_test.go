package mailtools

import (
	"reflect"
	"testing"
)

func TestRenderFillsTheFieldsForOnePerson(t *testing.T) {
	p := Person{Name: "Ada Lovelace", Email: "ada@x.example"}
	got := Render("Hi {{first_name}} ({{ name }}), we have {{email}}. {{company}} stays.", p)
	want := "Hi Ada (Ada Lovelace), we have ada@x.example. {{company}} stays."
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestANameLessPersonGetsTheirAddress(t *testing.T) {
	if got := Render("Hi {{first_name}}", Person{Email: "x@y.example"}); got != "Hi x@y.example" {
		t.Fatalf("got %q", got)
	}
}

func TestUnknownFieldsAreReported(t *testing.T) {
	if got := Unknown("{{name}} {{company}} {{ plant }} {{company}}"); !reflect.DeepEqual(got, []string{"company", "plant"}) {
		t.Fatalf("got %v", got)
	}
}

func TestParseTakesNamesAddressesAndDropsDuplicates(t *testing.T) {
	people, bad := Parse("Ada <ADA@x.example>, b@y.example\nada@x.example; not-an-address; \"Cy Z\" <c@z.example>")
	if len(people) != 3 || people[0].Name != "Ada" || people[0].Email != "ada@x.example" || people[2].Name != "Cy Z" {
		t.Fatalf("people %v", people)
	}
	if !reflect.DeepEqual(bad, []string{"not-an-address"}) {
		t.Fatalf("bad %v", bad)
	}
}
