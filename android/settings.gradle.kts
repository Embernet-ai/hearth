pluginManagement {
    repositories { google(); mavenCentral(); gradlePluginPortal() }
}
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google(); mavenCentral()
        // LiveKit's audio switcher is only published here, so this repository answers for that one group and nothing else.
        maven("https://jitpack.io") { content { includeGroup("com.github.davidliu") } }
    }
}
rootProject.name = "hearth-android"
include(":app", ":pdftools")
// The PDF viewer, signer and scanner Halyard and Hearth share live in the public halyard repository (android/pdftools). A build checks halyard out
// at the sha in HALYARD_SHA beside this folder (../halyard), which is not committed.
project(":pdftools").projectDir = file("../halyard/android/pdftools")
