package com.revellc.reve

import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp

@Composable
internal fun PropertyListScreen(model: WorkspaceModel, scheduling: Boolean = false) {
    if (scheduling) PhoneBack(model)
    if (model.properties.isEmpty() && !model.busy && model.error == null) {
        Text("Your assigned properties will appear here.")
    }
    if (model.properties.isNotEmpty()) Column {
        HorizontalDivider()
        model.properties.forEach { property ->
            Row(
                Modifier.fillMaxWidth().heightIn(min = 76.dp).clickable(role = Role.Button) {
                    val next = if (scheduling) Page.ScheduleJob(property.id) else Page.PropertyDetails(property.id)
                    model.open(next, rememberCurrent = true)
                }.padding(horizontal = 2.dp, vertical = 9.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                PropertyThumbnail(property.id)
                Text(property.name, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
                PhoneIcon(R.drawable.workspace_next, 16, MaterialTheme.colorScheme.onSurfaceVariant)
            }
            HorizontalDivider()
        }
    }
}

@Composable
private fun PropertyThumbnail(id: String) {
    // These are the fixed property IDs for the two pilot listings seeded by the API.
    val image = when (id) {
        "10000000-0000-4000-8000-000000000001" -> R.drawable.listing_mare
        "10000000-0000-4000-8000-000000000002" -> R.drawable.listing_jacaranda
        else -> null
    }
    val size = Modifier.size(width = 76.dp, height = 56.dp)
    val shape = MaterialTheme.shapes.small
    if (image != null) {
        Image(painterResource(image), contentDescription = null, size.clip(shape), contentScale = ContentScale.Crop)
    } else {
        Surface(modifier = size, shape = shape, color = MaterialTheme.colorScheme.surfaceVariant) {
            Box(contentAlignment = Alignment.Center) {
                PhoneIcon(R.drawable.workspace_properties, 22, MaterialTheme.colorScheme.primary)
            }
        }
    }
}

@Composable
internal fun PhonePropertyDetails(model: WorkspaceModel) {
    val role = model.account?.role
    PhoneBack(model, if (role == "worker") Page.Jobs else Page.Properties)
    val property = model.property ?: return
    Detail("Access instructions", property.accessInstructions)
    PhoneLink("View property jobs") { model.open(Page.PropertyJobs(property.id), rememberCurrent = true) }
    if (role != "worker") {
        ChatAction(model, "Property chat", "property", propertyId = property.id)
        PhoneLink("Stay earnings") { model.open(Page.Stays(property = property.id), rememberCurrent = true) }
        PhoneLink("Property activity") { model.open(Page.PropertyActivity(property.id), rememberCurrent = true) }
    }
    if (role == "owner" || model.account?.access?.actor("owner")?.properties?.contains(property.id) == true) {
        PhoneLink("Notification preferences") { model.open(Page.NotificationPreferences(property.id), rememberCurrent = true) }
    }
    if (role == "manager") {
        PhoneLink("Schedule job") { model.open(Page.ScheduleJob(property.id), rememberCurrent = true) }
        PhoneLink("Automatic jobs and stays") { model.open(Page.Automation(property.id), rememberCurrent = true) }
        PhoneLink("Record received income") { model.open(Page.NewIncomeReceipt(property.id), rememberCurrent = true) }
        PhoneLink("Property checklist instructions") { model.open(Page.PropertyChecklist(property.id), rememberCurrent = true) }
    }
}
