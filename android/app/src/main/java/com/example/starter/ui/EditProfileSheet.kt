package com.example.starter.ui

import android.content.ContentResolver
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts.PickVisualMedia
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import com.example.starter.R
import com.example.starter.data.PhotoChange
import com.example.starter.data.UiText
import java.io.ByteArrayOutputStream
import java.io.IOException
import kotlin.math.max
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** O nome e a foto. É tarefa com começo e fim, e por isso folha (ADR 08). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EditProfileSheet(model: AccountViewModel, onDismiss: () -> Unit) {
    val user = model.user ?: return
    var name by rememberSaveable { mutableStateOf(user.name) }
    var photo by remember { mutableStateOf<PhotoChange>(PhotoChange.Keep) }
    val resolver = LocalContext.current.contentResolver
    val scope = rememberCoroutineScope()
    ClearErrorOnLeave(model)

    // O seletor do sistema: o app só recebe a foto escolhida, e não pede acesso à galeria.
    val picker = rememberLauncherForActivityResult(PickVisualMedia()) { uri ->
        if (uri != null) {
            scope.launch {
                val jpeg = withContext(Dispatchers.IO) { avatarJpeg(resolver, uri) }
                model.error = if (jpeg == null) UiText.Resource(R.string.could_not_open_this_photo) else null
                if (jpeg != null) photo = PhotoChange.Replace(jpeg)
            }
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        FormColumn(Modifier.imePadding()) {
            Text(stringResource(R.string.edit_profile), style = MaterialTheme.typography.titleLarge)
            val image: Any? = when (val change = photo) {
                PhotoChange.Keep -> user.photoUrl
                PhotoChange.Remove -> null
                is PhotoChange.Replace -> change.jpeg
            }
            Avatar(image, name, 96.dp, Modifier.align(Alignment.CenterHorizontally))
            OutlinedButton(
                onClick = { picker.launch(PickVisualMediaRequest(PickVisualMedia.ImageOnly)) },
                modifier = Modifier.fillMaxWidth(),
            ) { Text(stringResource(R.string.choose_a_photo)) }
            if (image != null) {
                TextButton(onClick = { photo = PhotoChange.Remove }, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.remove_photo))
                }
            }
            OutlinedTextField(
                name, { name = it },
                label = { Text(stringResource(R.string.name)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            ErrorLine(model.error)
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp, Alignment.End), modifier = Modifier.fillMaxWidth()) {
                TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) }
                Button(
                    onClick = { model.updateProfile(name, photo, onDismiss) },
                    enabled = !model.busy && (name != user.name || photo != PhotoChange.Keep),
                ) { Text(stringResource(R.string.save)) }
            }
        }
    }
}

/** A foto da pessoa, ou a inicial dela enquanto não há foto. [image] é a URL, ou os bytes recém-escolhidos. */
@Composable
fun Avatar(image: Any?, name: String, size: Dp, modifier: Modifier = Modifier) {
    Box(
        modifier = modifier.size(size).clip(CircleShape)
            .background(MaterialTheme.colorScheme.surfaceVariant).clearAndSetSemantics { },
        contentAlignment = Alignment.Center,
    ) {
        Text(name.take(1).uppercase(), style = MaterialTheme.typography.titleLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (image != null) {
            AsyncImage(image, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.size(size))
        }
    }
}

/** O lado maior, em pixels: sobra para um círculo de tela e cabe em poucas dezenas de KB. */
private const val AVATAR_SIDE = 640

/**
 * Reduz e regrava em JPEG. Regravar também tira o que a câmera anota no arquivo, como o lugar da
 * foto. Nulo quando o arquivo não se abre como imagem.
 */
private fun avatarJpeg(resolver: ContentResolver, uri: Uri): ByteArray? = try {
    val bitmap = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
        ImageDecoder.decodeBitmap(ImageDecoder.createSource(resolver, uri)) { decoder, info, _ ->
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            val scale = AVATAR_SIDE.toFloat() / max(info.size.width, info.size.height)
            if (scale < 1) {
                decoder.setTargetSize(max(1, (info.size.width * scale).toInt()), max(1, (info.size.height * scale).toInt()))
            }
        }
    } else {
        // Antes do Android 9. Reduz pela potência de dois, que é o que o leitor antigo faz sem
        // carregar a foto inteira na memória.
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
        val options = BitmapFactory.Options().apply {
            inSampleSize = max(1, Integer.highestOneBit(max(bounds.outWidth, bounds.outHeight) / AVATAR_SIDE))
        }
        resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, options) }
    }
    bitmap?.let { ByteArrayOutputStream().apply { it.compress(Bitmap.CompressFormat.JPEG, 85, this) }.toByteArray() }
} catch (_: IOException) {
    null
}
