"""Check the Go test stream in Linux CI. Native tests run in a separate job."""
import json
import sys

REQUIRED = {
    "TestAccountSessionLifecycle",
    "TestVersionsAndAccountIsolation",
    "TestPrivateNotebookWorkflow",
    "TestCommunityPublishingWorkflow",
    "TestAgentCatalog",
    "TestOAuthBrowserToMCP",
    "TestOAuthConcurrentReplay",
    "TestOAuthCodeOnlyAndDisconnect",
    "TestSourceTools",
    "TestAgentWorkspaceConsent",
    "TestWorkspaceWaitsAcrossStores",
    "TestAgentPrivateOutputs",
    "TestStaleAgentPermissions",
    "TestCommunityJSONPermissions",
    "TestOwnerAPIPrivatePublication",
    "TestOwnerAPIRegistrationAndOrigin",
    "TestWebGatewayIsolation",
    "TestSteamDraftAndPublicationCompareVersions",
}


def verify(events):
    missing = REQUIRED.copy()
    skipped = []
    for event in events:
        if event.get("Output"):
            print(event["Output"], end="")
        test = event.get("Test")
        if event["Action"] == "pass":
            missing.discard(test)
        elif event["Action"] == "skip" and test:  # Packages without tests also emit skip.
            skipped.append(test)
    if missing or skipped:
        raise SystemExit(f"Missing passes {sorted(missing)}, unexpected skips {skipped}")


if __name__ == "__main__":
    verify(map(json.loads, sys.stdin))
