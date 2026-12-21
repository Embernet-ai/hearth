package notify

import "testing"

// A training Alert reads as its title, word for word, with nobody named as the actor, and opens the University.
func TestATrainingAlertIsItsOwnSentence(t *testing.T) {
	n := &Notification{Reason: ReasonTraining, EntityType: "training", EntityID: "x", Title: "Ada Lovelace is a Hard Target\u2122. Congratulations on completing the training."}
	if got := n.Sentence(); got != n.Title {
		t.Fatalf("the sentence is %q, want the title", got)
	}
	if n.Href() != "/university" {
		t.Fatalf("it opens %q, want /university", n.Href())
	}
}
