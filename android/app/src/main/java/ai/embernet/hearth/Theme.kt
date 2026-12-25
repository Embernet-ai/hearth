package ai.embernet.hearth

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable

/** The phone app's look: light or dark as the phone's system setting says, the way the web Hearth follows prefers-color-scheme. */
@Composable
fun HearthTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = if (dark) darkColorScheme() else lightColorScheme()) {
        Surface(color = MaterialTheme.colorScheme.background, content = content)
    }
}
