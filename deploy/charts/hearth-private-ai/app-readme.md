# Hearth with Private AI

Hearth is your plant's own hub for work orders, tasks, documents and team chat, and Hearth with Private AI adds a private AI assistant that answers plain-English questions from those records while your data stays in your building.

What your team gets:

- One EmberNet Store install sets up Hearth and its private AI assistant together, ready to answer the same day.
- Answers come from the work orders, tasks, documents and chat in Hearth, so every reply is about your plant.
- Answers that respect each person's permissions, so every user sees the records they are cleared to see.
- Every question is logged with who asked and which AI answered, so managers see how the assistant is used.

Install Hearth instead when your node has no GPU. It works the same, and you can connect any assistant you already use.

## Before installing

The Hearth credentials Secret, as for Hearth (see the Hearth chart's readme), and a node with a GPU that the GPU scheduling app
manages. The model downloads once when the app first starts, and the assistant answers as soon as it is ready.

Set the model and the rest of the Hearth settings under `hearth:` and the private assistant's settings under `embernet-private-model:`.
