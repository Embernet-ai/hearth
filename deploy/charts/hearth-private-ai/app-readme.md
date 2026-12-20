# Hearth with Private AI

Your own assistant, on your own GPU, inside the free workspace that does everything Google Workspace does. Ask it a question. It answers from your own tasks, documents, contacts, and chat, as the person asking, with the sources cited. Your prompts and files never leave your building.

This is the same Hearth chart and the same image as the Hearth card, plus the Private AI model server, wired to each other for you.
No GPU? Install Hearth: it works the same and you can connect any assistant you already use.

## Before installing

The Hearth credentials Secret, as for Hearth (see the Hearth chart's readme), and a node with a GPU that the GPU scheduling app
manages. The model downloads once when the app first starts, and the assistant answers as soon as it is ready.

Set the model and the rest of the Hearth settings under `hearth:` and the model server's under `embernet-private-model:`.
