package dev.lisurgut.main3

import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp

// The segmented container and row geometry are adapted from ryNet SettingsRows.kt.
@Composable
internal fun RynetSection(title: String? = null, content: @Composable ColumnScope.() -> Unit) {
    title?.let { Text(it, color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelLarge,
        modifier = Modifier.padding(start = 16.dp, bottom = 8.dp)) }
    Column(Modifier.fillMaxWidth().padding(bottom = 16.dp).clip(RoundedCornerShape(24.dp)),
        verticalArrangement = Arrangement.spacedBy(2.dp), content = content)
}

@Composable
internal fun RynetRow(title: String, subtitle: String? = null, leading: (@Composable () -> Unit)? = null,
                      trailing: (@Composable () -> Unit)? = null, onClick: (() -> Unit)? = null) {
    val body: @Composable () -> Unit = {
        ListItem(headlineContent = { Text(title, maxLines = 1) },
            supportingContent = subtitle?.let { text -> { Text(text, maxLines = 1) } },
            leadingContent = leading, trailingContent = trailing,
            colors = ListItemDefaults.colors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
            modifier = Modifier.fillMaxWidth())
    }
    val shape = RoundedCornerShape(6.dp)
    if (onClick == null) Surface(shape = shape, content = body)
    else Surface(onClick = onClick, shape = shape, content = body)
}

@Composable
internal fun RynetField(value: String, onChange: (String) -> Unit, title: String, modifier: Modifier = Modifier,
                       singleLine: Boolean = true, kind: KeyboardType = KeyboardType.Text,
                       icon: (@Composable () -> Unit)? = null, supporting: String? = null,
                       trailing: (@Composable () -> Unit)? = null, capsule: Boolean = false) {
    TextField(value, onChange, modifier, label = { Text(title) }, leadingIcon = icon, trailingIcon = trailing,
        shape = if (capsule) CircleShape else TextFieldDefaults.shape,
        colors = if (capsule) TextFieldDefaults.colors(
            focusedIndicatorColor = androidx.compose.ui.graphics.Color.Transparent,
            unfocusedIndicatorColor = androidx.compose.ui.graphics.Color.Transparent,
        ) else TextFieldDefaults.colors(),
        supportingText = supporting?.let { hint -> { Text(hint) } }, singleLine = singleLine,
        maxLines = if(singleLine) 1 else 4,
        keyboardOptions = KeyboardOptions(keyboardType = kind),
        visualTransformation = if (kind == KeyboardType.Password) PasswordVisualTransformation() else VisualTransformation.None)
}

@Composable
internal fun RynetAvatar(name: String, bitmap: Bitmap?, size: Int = 40) {
    val colors = MaterialTheme.colorScheme
    Surface(Modifier.size(size.dp), shape = CircleShape, color = colors.secondaryContainer,
        contentColor = colors.onSecondaryContainer) {
        Box(contentAlignment = Alignment.Center) {
            if (bitmap == null) Text(name.removePrefix("@").take(1).uppercase().ifBlank { "@" },
                style = MaterialTheme.typography.titleSmall)
            else Image(bitmap.asImageBitmap(), "Аватар пользователя", Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
        }
    }
}

@Composable
internal fun MainMark() {
    Image(painterResource(R.drawable.icon), contentDescription = null, modifier = Modifier.size(68.dp))
}

@Composable
internal fun RynetAction(text: String, enabled: Boolean, click: () -> Unit) {
    Button(onClick = click, enabled = enabled, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)) { Text(text) }
}

