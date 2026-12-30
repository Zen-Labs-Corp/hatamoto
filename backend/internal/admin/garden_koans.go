package admin

import (
	"math/rand/v2"

	"hatamoto.dev/core/internal/i18n"
)

// gardenKoans are the lines the Overview shows under "Nothing to tend", one picked at random
// per page view: Zen and Japanese sayings first, then lines from the Upanishads, Kabir, Ramana
// and the Gita. Only the line itself is shown, without a source. Each line is a catalog id
// (admin.koan.kNN) so a language pack can give the saying in its language.
var gardenKoans = []string{
	i18n.AM("admin.koan.k01", "Why are you still carrying her?"),
	i18n.AM("admin.koan.k02", "Before enlightenment, chop wood, carry water. After enlightenment, chop wood, carry water."),
	i18n.AM("admin.koan.k03", "If you meet the Buddha, kill the Buddha."),
	i18n.AM("admin.koan.k04", "What is the sound of one hand clapping?"),
	i18n.AM("admin.koan.k05", "Does a dog have Buddha nature? Mu."),
	i18n.AM("admin.koan.k06", "Show me your original face, the one you had before your parents were born."),
	i18n.AM("admin.koan.k07", "Have you eaten your rice? Then wash your bowl."),
	i18n.AM("admin.koan.k08", "Not the wind, not the flag. The mind is moving."),
	i18n.AM("admin.koan.k09", "Every day is a good day."),
	i18n.AM("admin.koan.k10", "The ten thousand things return to the one. Where does the one return?"),
	i18n.AM("admin.koan.k11", "Is that so?"),
	i18n.AM("admin.koan.k12", "Your cup is already full. How can I show you Zen?"),
	i18n.AM("admin.koan.k13", "The cypress tree in the courtyard."),
	i18n.AM("admin.koan.k14", "When hungry, eat. When tired, sleep."),
	i18n.AM("admin.koan.k15", "Sitting quietly, doing nothing, spring comes, and the grass grows by itself."),
	i18n.AM("admin.koan.k16", "The thief left it behind: the moon at my window."),
	i18n.AM("admin.koan.k17", "I know only what is enough."),
	i18n.AM("admin.koan.k18", "An old pond. A frog jumps in. The sound of water."),
	i18n.AM("admin.koan.k19", "No snowflake ever falls in the wrong place."),
	i18n.AM("admin.koan.k20", "In the beginner's mind there are many possibilities. In the expert's mind there are few."),
	i18n.AM("admin.koan.k21", "Step forward from the top of a hundred-foot pole."),
	i18n.AM("admin.koan.k22", "A finger pointing at the moon is not the moon."),
	i18n.AM("admin.koan.k23", "Three pounds of flax."),
	i18n.AM("admin.koan.k24", "The great way has no gate."),
	i18n.AM("admin.koan.k25", "Empty-handed I entered the world. Barefoot I leave it."),
	i18n.AM("admin.koan.k26", "Ordinary mind is the way."),
	i18n.AM("admin.koan.k27", "Do not seek the truth. Only stop cherishing opinions."),
	i18n.AM("admin.koan.k28", "The great way is not difficult for those who have no preferences."),
	i18n.AM("admin.koan.k29", "First mountains are mountains. Then they are not. Then they are mountains again."),
	i18n.AM("admin.koan.k30", "Zhaozhou took off his sandals, put them on his head and walked out."),
	i18n.AM("admin.koan.k31", "The obstacle is the path."),
	i18n.AM("admin.koan.k32", "Let go, or be dragged."),
	i18n.AM("admin.koan.k33", "Juzhi raised one finger."),
	i18n.AM("admin.koan.k34", "Why did Bodhidharma come from the West? Sitting long, getting tired."),
	i18n.AM("admin.koan.k35", "Form is emptiness, emptiness is form."),
	i18n.AM("admin.koan.k36", "“Master!” “Yes?” “Be awake!” “Yes!”"),
	i18n.AM("admin.koan.k37", "To study the self is to forget the self."),
	i18n.AM("admin.koan.k38", "If you cannot find the truth right where you are, where else do you expect to find it?"),
	i18n.AM("admin.koan.k39", "Firewood becomes ash. It does not become firewood again."),
	i18n.AM("admin.koan.k40", "The moon in the water: the water is not broken, the moon is not wet."),
	i18n.AM("admin.koan.k41", "Too lazy to be ambitious, I let the world take care of itself."),
	i18n.AM("admin.koan.k42", "Ten days of rice in my bag, a bundle of twigs by the fire. Why ask about delusion and enlightenment?"),
	i18n.AM("admin.koan.k43", "Do not seek to follow in the footsteps of the wise. Seek what they sought."),
	i18n.AM("admin.koan.k44", "Every day is a journey, and the journey itself is home."),
	i18n.AM("admin.koan.k45", "This world of dew is a world of dew, and yet, and yet."),
	i18n.AM("admin.koan.k46", "O snail, climb Mount Fuji, but slowly, slowly."),
	i18n.AM("admin.koan.k47", "The barn has burned down. Now I can see the moon."),
	i18n.AM("admin.koan.k48", "This very place is the lotus land. This very body, the Buddha."),
	i18n.AM("admin.koan.k49", "Go and have some tea."),
	i18n.AM("admin.koan.k50", "When you walk, walk. When you sit, sit. Above all, don't wobble."),
	i18n.AM("admin.koan.k51", "Just be ordinary, nothing special."),
	i18n.AM("admin.koan.k52", "Hauling water, carrying firewood: this is miraculous power."),
	i18n.AM("admin.koan.k53", "Tea and Zen are one taste."),
	i18n.AM("admin.koan.k54", "Flowers are flowers, and people are people, only because they know when to fall."),
	i18n.AM("admin.koan.k55", "Fall seven times, stand up eight."),
	i18n.AM("admin.koan.k56", "The bamboo shadows sweep the stairs, yet no dust is stirred."),
	i18n.AM("admin.koan.k57", "Blue mountains are blue mountains. White clouds are white clouds."),
	i18n.AM("admin.koan.k58", "The wild geese do not mean to cast a reflection. The water has no mind to hold it."),
	i18n.AM("admin.koan.k59", "Vast emptiness, nothing holy."),
	i18n.AM("admin.koan.k60", "Bring me your mind and I will put it to rest."),
	i18n.AM("admin.koan.k61", "You are that."),
	i18n.AM("admin.koan.k62", "Not this, not this."),
	i18n.AM("admin.koan.k63", "What the eye cannot see, but by which the eye sees: know that."),
	i18n.AM("admin.koan.k64", "That is full, this is full. Take the full from the full and the full remains."),
	i18n.AM("admin.koan.k65", "Who am I?"),
	i18n.AM("admin.koan.k66", "I laugh when I hear that the fish in the water is thirsty."),
	i18n.AM("admin.koan.k67", "The musk is in the deer, but it seeks it in the grass."),
	i18n.AM("admin.koan.k68", "Slowly, mind, slowly. The gardener pours a hundred buckets, but the fruit comes in its season."),
	i18n.AM("admin.koan.k69", "You have a right to the work, never to its fruits."),
	i18n.AM("admin.koan.k70", "One who sees inaction in action, and action in inaction, is wise."),
	i18n.AM("admin.koan.k71", "You are not the doer. You are not the one who enjoys."),
	i18n.AM("admin.koan.k72", "There is no birth, no death, no one bound, no one seeking freedom."),
}

// gardenKoan is the id of one of gardenKoans, picked at random.
func gardenKoan() string {
	return gardenKoans[rand.IntN(len(gardenKoans))]
}
