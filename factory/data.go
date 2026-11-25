package factory

// The lists that a Faker picks from.

var firstNames = []string{
	"Aaliyah", "Abigail", "Ada", "Adrian", "Aiden", "Alec", "Alice", "Amara", "Amelia", "Andre",
	"Ari", "Aurora", "Ayla", "Beatrice", "Benjamin", "Caleb", "Camila", "Carlos", "Chloe", "Clara",
	"Daniel", "Dario", "Delia", "Eli", "Elena", "Emma", "Ethan", "Ezra", "Felix", "Fiona",
	"Gabriel", "Grace", "Hana", "Harper", "Hugo", "Ines", "Isaac", "Ivy", "Jack", "Jade",
	"Jonah", "Julia", "Kai", "Kenji", "Lena", "Leo", "Lila", "Lucas", "Luna", "Maya",
	"Mateo", "Mia", "Miles", "Nadia", "Noah", "Nora", "Oliver", "Olivia", "Omar", "Paige",
	"Priya", "Quinn", "Rafael", "Rosa", "Ruby", "Samuel", "Sofia", "Taylor", "Theo", "Uma",
	"Victor", "Violet", "Wes", "Willa", "Xavier", "Yara", "Yusuf", "Zane", "Zara", "Zoe",
}

var lastNames = []string{
	"Abbott", "Adams", "Alvarez", "Bauer", "Bennett", "Brooks", "Carter", "Chen", "Collins", "Cruz",
	"Daniels", "Diaz", "Dubois", "Ellis", "Evans", "Fischer", "Foster", "Garcia", "Gray", "Hayes",
	"Hirthe", "Hughes", "Ito", "Jensen", "Johnson", "Kaur", "Keller", "Kim", "Klein", "Kowalski",
	"Lambert", "Larsen", "Lee", "Lopez", "Martin", "Meyer", "Mills", "Moreau", "Murphy", "Nakamura",
	"Nguyen", "Novak", "Okafor", "Olsen", "Ortiz", "Otwell", "Park", "Patel", "Perez", "Quinn",
	"Ramos", "Reed", "Reyes", "Rossi", "Russo", "Sato", "Schmidt", "Silva", "Singh", "Sullivan",
	"Tanaka", "Torres", "Turner", "Vargas", "Vogel", "Walker", "Ward", "Weber", "Wright", "Young",
}

var emailDomains = []string{"example.com", "example.org", "example.net"}

var words = []string{
	"a", "ab", "accusamus", "ad", "adipisci", "alias", "aliquam", "amet", "animi", "aperiam",
	"architecto", "aspernatur", "assumenda", "at", "aut", "autem", "beatae", "blanditiis", "commodi", "consectetur",
	"consequatur", "corporis", "culpa", "cum", "cumque", "debitis", "delectus", "deleniti", "dicta", "dolor",
	"dolore", "dolorem", "dolores", "ducimus", "ea", "eaque", "earum", "eius", "eligendi", "enim",
	"eos", "error", "esse", "est", "et", "eum", "eveniet", "ex", "excepturi", "exercitationem",
	"explicabo", "facere", "facilis", "fuga", "fugiat", "harum", "hic", "id", "illo", "impedit",
	"in", "incidunt", "inventore", "ipsa", "ipsam", "ipsum", "iste", "itaque", "iure", "labore",
	"laboriosam", "laudantium", "libero", "magnam", "magni", "maiores", "maxime", "minima", "minus", "modi",
	"molestiae", "mollitia", "nam", "natus", "necessitatibus", "nemo", "neque", "nesciunt", "nihil", "nisi",
	"nobis", "non", "nostrum", "nulla", "numquam", "occaecati", "odio", "odit", "officia", "omnis",
	"optio", "pariatur", "perferendis", "placeat", "porro", "possimus", "praesentium", "provident", "quae", "quaerat",
	"quas", "quia", "quibusdam", "quidem", "quis", "quisquam", "quo", "quod", "quos", "ratione",
	"recusandae", "reiciendis", "rem", "repellat", "repellendus", "rerum", "saepe", "sapiente", "sed", "sequi",
	"similique", "sint", "sit", "soluta", "sunt", "suscipit", "tempora", "tempore", "temporibus", "tenetur",
	"totam", "ullam", "unde", "ut", "vel", "velit", "veniam", "veritatis", "vero", "vitae",
	"voluptas", "voluptate", "voluptatem", "voluptates", "voluptatibus", "voluptatum",
}

var companySuffixes = []string{"Group", "and Sons", "Inc", "LLC", "Ltd", "Partners", "Labs", "Studio"}

var cities = []string{
	"Amsterdam", "Arlington", "Austin", "Barcelona", "Berlin", "Boston", "Chicago", "Denver", "Dublin", "Glasgow",
	"Lisbon", "Little Rock", "London", "Lyon", "Madison", "Melbourne", "Montreal", "Nashville", "Oakland", "Osaka",
	"Oslo", "Portland", "Porto", "Raleigh", "Seattle", "Seoul", "Stockholm", "Toronto", "Vienna", "Zurich",
}

var states = []string{
	"Alabama", "Alaska", "Arizona", "Arkansas", "California", "Colorado", "Connecticut", "Delaware", "Florida", "Georgia",
	"Hawaii", "Idaho", "Illinois", "Indiana", "Iowa", "Kansas", "Kentucky", "Louisiana", "Maine", "Maryland",
	"Massachusetts", "Michigan", "Minnesota", "Mississippi", "Missouri", "Montana", "Nebraska", "Nevada", "New Hampshire", "New Jersey",
	"New Mexico", "New York", "North Carolina", "North Dakota", "Ohio", "Oklahoma", "Oregon", "Pennsylvania", "Rhode Island", "South Carolina",
	"South Dakota", "Tennessee", "Texas", "Utah", "Vermont", "Virginia", "Washington", "West Virginia", "Wisconsin", "Wyoming",
}

var countries = []struct{ name, code string }{
	{"Argentina", "AR"}, {"Australia", "AU"}, {"Austria", "AT"}, {"Belgium", "BE"}, {"Brazil", "BR"},
	{"Canada", "CA"}, {"Chile", "CL"}, {"Colombia", "CO"}, {"Denmark", "DK"}, {"Egypt", "EG"},
	{"Finland", "FI"}, {"France", "FR"}, {"Germany", "DE"}, {"Ghana", "GH"}, {"Greece", "GR"},
	{"India", "IN"}, {"Indonesia", "ID"}, {"Ireland", "IE"}, {"Italy", "IT"}, {"Japan", "JP"},
	{"Kenya", "KE"}, {"Mexico", "MX"}, {"Netherlands", "NL"}, {"New Zealand", "NZ"}, {"Nigeria", "NG"},
	{"Norway", "NO"}, {"Peru", "PE"}, {"Philippines", "PH"}, {"Poland", "PL"}, {"Portugal", "PT"},
	{"Singapore", "SG"}, {"South Africa", "ZA"}, {"South Korea", "KR"}, {"Spain", "ES"}, {"Sweden", "SE"},
	{"Switzerland", "CH"}, {"Thailand", "TH"}, {"United Kingdom", "GB"}, {"United States", "US"}, {"Vietnam", "VN"},
}

var streetNames = []string{
	"Ash", "Birch", "Cedar", "Cherry", "Chestnut", "Elm", "Hickory", "Lake", "Laurel", "Maple",
	"Meadow", "Mill", "Oak", "Park", "Pine", "Ridge", "River", "Spruce", "Sunset", "Willow",
}

var streetSuffixes = []string{"Street", "Avenue", "Road", "Lane", "Drive", "Court", "Way", "Boulevard"}
