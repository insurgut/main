package dev.lisurgut.main3

import android.graphics.Bitmap
import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.input.*
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

@Composable
internal fun RynetSection(
    title: String? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    title?.let {
        Text(
            text = it,
            color = MaterialTheme.colorScheme.primary,
            style = MaterialTheme.typography.labelLarge,
            modifier = Modifier.padding(start = 16.dp, bottom = 8.dp),
        )
    }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(bottom = 16.dp)
            .clip(RoundedCornerShape(28.dp)),
        verticalArrangement = Arrangement.spacedBy(2.dp),
        content = content,
    )
}

@Composable
internal fun RynetRow(
    title: String,
    subtitle: String? = null,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
    onClick: (() -> Unit)? = null,
) {
    val supporting: (@Composable () -> Unit)? = subtitle?.let { text ->
        { Text(text, maxLines = 2, overflow = TextOverflow.Ellipsis) }
    }
    val body: @Composable () -> Unit = {
        ListItem(
            headlineContent = { Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis) },
            supportingContent = supporting,
            leadingContent = leading,
            trailingContent = trailing,
            colors = ListItemDefaults.colors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
            modifier = Modifier.fillMaxWidth().heightIn(min = if (subtitle == null) 56.dp else 72.dp),
        )
    }
    if (onClick == null) {
        Surface(shape = RoundedCornerShape(10.dp), content = body)
    } else {
        Surface(onClick = onClick, shape = RoundedCornerShape(10.dp), content = body)
    }
}

@Composable
internal fun RynetField(
    value: String,
    onChange: (String) -> Unit,
    title: String,
    modifier: Modifier = Modifier,
    singleLine: Boolean = true,
    kind: KeyboardType = KeyboardType.Text,
    icon: (@Composable () -> Unit)? = null,
    supporting: String? = null,
    trailing: (@Composable () -> Unit)? = null,
    capsule: Boolean = false,
) {
    val supportingContent: (@Composable () -> Unit)? = supporting?.let { text ->
        { Text(text) }
    }
    TextField(
        value = value,
        onValueChange = onChange,
        modifier = modifier,
        label = { Text(title) },
        leadingIcon = icon,
        trailingIcon = trailing,
        shape = if (capsule) CircleShape else TextFieldDefaults.shape,
        colors = if (capsule) {
            TextFieldDefaults.colors(
                focusedIndicatorColor = Color.Transparent,
                unfocusedIndicatorColor = Color.Transparent,
                focusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                unfocusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
            )
        } else TextFieldDefaults.colors(),
        supportingText = supportingContent,
        singleLine = singleLine,
        maxLines = if (singleLine) 1 else 4,
        keyboardOptions = KeyboardOptions(keyboardType = kind),
        visualTransformation = if (kind == KeyboardType.Password) PasswordVisualTransformation() else VisualTransformation.None,
    )
}

@Composable
internal fun RynetAvatar(name: String, bitmap: Bitmap?, size: Int = 40) {
    val colors = MaterialTheme.colorScheme
    Surface(
        modifier = Modifier.size(size.dp),
        shape = CircleShape,
        color = colors.secondaryContainer,
        contentColor = colors.onSecondaryContainer,
    ) {
        Box(contentAlignment = Alignment.Center) {
            if (bitmap == null) {
                Text(name.removePrefix("@").take(1).uppercase().ifBlank { "@" })
            } else {
                Image(
                    bitmap = bitmap.asImageBitmap(),
                    contentDescription = "Аватар",
                    modifier = Modifier.fillMaxSize(),
                    contentScale = ContentScale.Crop,
                )
            }
        }
    }
}
@Composable internal fun MainMark(){Image(painterResource(R.drawable.icon),null,Modifier.size(68.dp))}
@Composable internal fun RynetAction(text:String,enabled:Boolean,click:()->Unit){Button(onClick=click,modifier=Modifier.fillMaxWidth().heightIn(min=48.dp),enabled=enabled){Text(text)}}

private data class NavItem(val page:String,val label:String,val selected:ImageVector,val idle:ImageVector)

@Composable
internal fun MainNavigation(page:String,select:(String)->Unit,newChat:()->Unit){
    val items=listOf(
        NavItem("chats","Чаты",Icons.Filled.ChatBubble,Icons.Outlined.ChatBubbleOutline),
        NavItem("search","Поиск",Icons.Filled.Search,Icons.Outlined.Search),
        NavItem("settings","Настройки",Icons.Filled.Settings,Icons.Outlined.Settings),
    )
    Row(
        modifier=Modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .padding(start=16.dp,end=16.dp,top=8.dp,bottom=12.dp),
        horizontalArrangement=Arrangement.spacedBy(10.dp),
        verticalAlignment=Alignment.CenterVertically,
    ){
        Surface(
            modifier=Modifier.weight(1f).height(64.dp),
            shape=CircleShape,
            color=MaterialTheme.colorScheme.surfaceContainerHigh,
            tonalElevation=3.dp,
            shadowElevation=3.dp,
        ){
            Row(Modifier.fillMaxSize().padding(horizontal=8.dp),Arrangement.SpaceEvenly,Alignment.CenterVertically){
                items.forEach{i->
                    val active=page==i.page
                    Surface(
                        onClick={select(i.page)},
                        shape=CircleShape,
                        color=if(active)MaterialTheme.colorScheme.secondaryContainer else Color.Transparent,
                        contentColor=if(active)MaterialTheme.colorScheme.onSecondaryContainer else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier=Modifier.height(48.dp),
                    ){
                        Row(
                            Modifier.padding(horizontal=if(active)14.dp else 11.dp),
                            verticalAlignment=Alignment.CenterVertically,
                            horizontalArrangement=Arrangement.spacedBy(7.dp),
                        ){
                            Icon(if(active)i.selected else i.idle,i.label,Modifier.size(24.dp))
                            AnimatedVisibility(
                                visible=active,
                                enter=fadeIn(spring())+expandHorizontally(spring()),
                                exit=fadeOut(spring())+shrinkHorizontally(spring()),
                            ){Text(i.label,style=MaterialTheme.typography.labelLarge,maxLines=1)}
                        }
                    }
                }
            }
        }
        Surface(
            onClick=newChat,
            modifier=Modifier.size(64.dp),
            shape=RoundedCornerShape(20.dp),
            color=MaterialTheme.colorScheme.primaryContainer,
            contentColor=MaterialTheme.colorScheme.onPrimaryContainer,
            tonalElevation=3.dp,
            shadowElevation=3.dp,
        ){
            Box(contentAlignment=Alignment.Center){Icon(Icons.Filled.Add,"Новый чат",Modifier.size(28.dp))}
        }
    }
}
