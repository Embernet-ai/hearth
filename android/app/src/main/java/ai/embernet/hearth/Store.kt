package ai.embernet.hearth

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** What this phone remembers: which Hearth it talks to, the device token (sealed with a key the Android Keystore holds), and where the stream was. */
class Store(ctx: Context) {
    private val sp = ctx.applicationContext.getSharedPreferences("hearth", Context.MODE_PRIVATE)

    var server: String
        get() = sp.getString("server", "") ?: ""
        set(v) = sp.edit().putString("server", v).apply()

    var token: String?
        get() = sp.getString("token", null)?.let { open(it) }
        set(v) { if (v == null) sp.edit().remove("token").apply() else sp.edit().putString("token", seal(v)).apply() }

    /** This person's id on this Hearth, kept after sign-in so lists of "mine" can ask for it. */
    var me: String
        get() = sp.getString("me", "") ?: ""
        set(v) = sp.edit().putString("me", v).apply()

    /** The holiday calendars this phone shows on its calendar tab (the keys the server lists, such as hol:us), chosen by the person. */
    var holidays: Set<String>
        get() = sp.getStringSet("holidays", emptySet()) ?: emptySet()
        set(v) = sp.edit().putStringSet("holidays", v).apply()

    /** The time zone the person reads their clock in, as the server last said it (an IANA name); empty until it has. */
    var zone: String
        get() = sp.getString("zone", "") ?: ""
        set(v) = sp.edit().putString("zone", v).apply()

    var lastEvent: Long
        get() = sp.getLong("last_event", -1)
        set(v) = sp.edit().putLong("last_event", v).apply()

    val signedIn: Boolean get() = server.isNotEmpty() && token != null

    fun signOutLocal() { sp.edit().remove("token").remove("last_event").apply() }

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        g.init(KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256).build())
        return g.generateKey()
    }

    private fun seal(plain: String): String {
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key()) }
        val ct = c.doFinal(plain.toByteArray())
        return Base64.encodeToString(c.iv + ct, Base64.NO_WRAP)
    }

    private fun open(sealed: String): String? = runCatching {
        val raw = Base64.decode(sealed, Base64.NO_WRAP)
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, raw.copyOfRange(0, 12))) }
        String(c.doFinal(raw, 12, raw.size - 12))
    }.getOrNull()

    companion object { private const val ALIAS = "hearth-device-token" }
}
