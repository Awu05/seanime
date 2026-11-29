package app.seanime.client

import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.inputmethod.EditorInfo
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.updatePadding
import androidx.lifecycle.lifecycleScope
import app.seanime.client.databinding.ActivitySetupBinding
import kotlinx.coroutines.launch

/** Asks for the server address and checks it before saving. */
class SetupActivity : AppCompatActivity() {

    private lateinit var binding: ActivitySetupBinding

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        binding = ActivitySetupBinding.inflate(layoutInflater)
        setContentView(binding.root)

        ViewCompat.setOnApplyWindowInsetsListener(binding.root) { v, insets ->
            val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.ime())
            v.updatePadding(top = bars.top, bottom = bars.bottom, left = bars.left, right = bars.right)
            insets
        }

        ServerPrefs.get(this)?.let { binding.urlInput.setText(it) }

        binding.connectButton.setOnClickListener { connect() }
        binding.urlInput.setOnEditorActionListener { _, actionId, _ ->
            if (actionId == EditorInfo.IME_ACTION_GO) {
                connect(); true
            } else false
        }
    }

    private fun connect() {
        binding.urlLayout.error = null
        val raw = binding.urlInput.text?.toString().orEmpty()
        if (raw.isBlank()) {
            binding.urlLayout.error = getString(R.string.setup_error_empty)
            return
        }
        val url = ServerPrefs.normalize(raw)
        if (url == null) {
            binding.urlLayout.error = getString(R.string.setup_error_invalid)
            return
        }

        setBusy(true)
        lifecycleScope.launch {
            val result = ServerPrefs.probe(url)
            setBusy(false)
            result.onSuccess {
                ServerPrefs.set(this@SetupActivity, url)
                startActivity(
                    Intent(this@SetupActivity, MainActivity::class.java)
                        .putExtra(MainActivity.EXTRA_RELOAD, true)
                        .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP),
                )
                finish()
            }.onFailure { e ->
                binding.urlLayout.error =
                    getString(R.string.setup_error_unreachable, url, e.message ?: e.javaClass.simpleName)
            }
        }
    }

    private fun setBusy(busy: Boolean) {
        binding.connectButton.isEnabled = !busy
        binding.urlInput.isEnabled = !busy
        binding.connectButton.text = getString(if (busy) R.string.setup_checking else R.string.setup_connect)
    }

    companion object {
        fun intent(context: Context) = Intent(context, SetupActivity::class.java)
    }
}
