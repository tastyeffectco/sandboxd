package agentauth

// CodexCLIVersion is the Codex CLI installed in the sandbox image
// (image/Dockerfile). ChatGPT's model catalog only lists the models this
// client version supports, so the engine asks for models as this version: an
// older number here hides the newest models. TestCodexVersionMatchesImage keeps
// the two in step.
const CodexCLIVersion = "0.180.0"
