package ai.embernet.hearth

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.widget.Toast
import androidx.browser.customtabs.CustomTabsIntent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** The browser comes back here (ai.embernet.hearth://signin) with a one-time code; the code and the kept PKCE verifier become this phone's device token. */
class SignInActivity : Activity() {
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        val uri = intent?.data
        val sp = getSharedPreferences("signin", MODE_PRIVATE)
        val verifier = sp.getString("verifier", null)
        val state = sp.getString("state", null)
        sp.edit().clear().apply()
        val err = uri?.getQueryParameter("error")
        val code = uri?.getQueryParameter("code")
        if (uri == null || verifier == null || state == null || uri.getQueryParameter("state") != state || (code == null && err == null)) {
            Toast.makeText(this, "That sign-in did not match. Try again.", Toast.LENGTH_LONG).show(); finish(); return
        }
        if (err != null) { Toast.makeText(this, err, Toast.LENGTH_LONG).show(); finish(); return }
        val store = Store(this)
        CoroutineScope(Dispatchers.IO).launch {
            val r = runCatching {
                val token = Api.exchange(Api(store).http, store.server, code!!, verifier, android.os.Build.MODEL)
                store.token = token
                store.me = Api(store).whoami().optString("principal_id")
                token
            }
            withContext(Dispatchers.Main) {
                r.onFailure { Toast.makeText(this@SignInActivity, it.message ?: "Sign-in failed", Toast.LENGTH_LONG).show() }
                r.onSuccess { store.lastEvent = -1; StreamService.start(this@SignInActivity) }
                startActivity(Intent(this@SignInActivity, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP))
                finish()
            }
        }
    }

    companion object {
        /** Opens the sign-in in a Custom Tab: the same sign-in as the web app, in the system browser. */
        fun begin(a: Activity, base: String) {
            val verifier = Api.newVerifier()
            val state = Api.newVerifier().take(24)
            a.getSharedPreferences("signin", MODE_PRIVATE).edit().putString("verifier", verifier).putString("state", state).apply()
            CustomTabsIntent.Builder().build().launchUrl(a, Api.loginUrl(base, Api.challenge(verifier), state))
        }
    }
}
