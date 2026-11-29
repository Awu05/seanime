plugins {
    id("com.android.application") version "9.5.3" apply false
    // AGP 9 compiles Kotlin itself ("built-in Kotlin"), so the app module doesn't
    // apply this plugin. Declaring it here only pins the Kotlin compiler version.
    id("org.jetbrains.kotlin.android") version "2.4.21" apply false
}
