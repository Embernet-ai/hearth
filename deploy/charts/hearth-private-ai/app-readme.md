# Hearth with Private AI

Hearth, the free workspace that does everything Google Workspace does on your own hardware, installed together with a language model
that runs on your own GPU. Your assistant answers from your own tasks, work orders, documents, contacts and chat, as the person asking,
and nothing leaves your building.

This is the same Hearth chart and the same image as the Hearth card, plus the Private AI model server, wired to each other for you.
No GPU? Install Hearth: it works the same and you can connect any assistant you already use.

## Before installing

The Hearth credentials Secret, as for Hearth (see the Hearth chart's readme), and a node with a GPU that the GPU scheduling app
manages. The model downloads once when the app first starts, and the assistant answers as soon as it is ready.

Set the model and the rest of the Hearth settings under `hearth:` and the model server's under `embernet-private-model:`.
